package lansync

import (
	"fmt"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"mytiez/internal/store"
)

func TestPeerHelpersAndAliasRules(t *testing.T) {
	if got := ParsePort("20000"); got != 20000 {
		t.Fatalf("ParsePort valid = %d, want 20000", got)
	}
	for _, bad := range []string{"", "0", "-1", "70000", "abc"} {
		if got := ParsePort(bad); got != DefaultPort {
			t.Fatalf("ParsePort(%q) = %d, want %d", bad, got, DefaultPort)
		}
	}

	peers := UpsertStoredPeer(nil, TrustedPeer{
		DeviceID:   "dev-1",
		DeviceName: "DESKTOP-RAW",
		Addr:       "192.168.1.10:19847",
		KeyBase64:  "k1",
		LastSeq:    5,
	})
	peers, changed := SetStoredPeerAlias(peers, "dev-1", "  书房 Mac  ")
	if !changed || peers[0].Alias != "书房 Mac" {
		t.Fatalf("expected alias set, changed=%v peer=%+v", changed, peers[0])
	}
	if got := PeerDisplayName(peers[0]); got != "书房 Mac" {
		t.Fatalf("PeerDisplayName = %q, want 书房 Mac", got)
	}
	if got := ResolveOriginDisplayName(peers, "dev-1", "OLD-NAME"); got != "书房 Mac" {
		t.Fatalf("ResolveOriginDisplayName(paired) = %q, want 书房 Mac", got)
	}
	if got := ResolveOriginDisplayName(peers, "dev-unknown", "OLD-NAME"); got != "OLD-NAME" {
		t.Fatalf("ResolveOriginDisplayName(unpaired) = %q, want OLD-NAME", got)
	}

	// Re-upserting and merging remote updates preserve Alias and non-zero LastSeq.
	peers = UpsertStoredPeer(peers, TrustedPeer{
		DeviceID:   "dev-1",
		DeviceName: "DESKTOP-NEW",
		Addr:       "192.168.1.20:19847",
		KeyBase64:  "k2",
	})
	if peers[0].Alias != "书房 Mac" || peers[0].LastSeq != 5 || peers[0].DeviceName != "DESKTOP-NEW" {
		t.Fatalf("expected upsert to preserve alias and lastSeq, got %+v", peers[0])
	}
	peers, changed = MergeStoredPeerUpdate(peers, TrustedPeer{
		DeviceID:   "dev-1",
		DeviceName: "DESKTOP-FINAL",
		LastSeen:   1000,
		LastSeq:    9,
	})
	if !changed || peers[0].Alias != "书房 Mac" || peers[0].DeviceName != "DESKTOP-FINAL" || peers[0].LastSeq != 9 {
		t.Fatalf("expected merge to update metadata and keep alias, changed=%v peer=%+v", changed, peers[0])
	}

	peers, changed = SetStoredPeerAlias(peers, "dev-1", "   ")
	if !changed || PeerDisplayName(peers[0]) != "DESKTOP-FINAL" {
		t.Fatalf("expected clearing alias to fall back to DeviceName, changed=%v peer=%+v", changed, peers[0])
	}

	peers = RemoveStoredPeer(peers, "dev-1")
	if len(peers) != 0 {
		t.Fatalf("expected peer removed, got %+v", peers)
	}
}

func TestManagerProbePeersCancelStopAndPingCache(t *testing.T) {
	var probeNotifies atomic.Int32
	mgrA := NewManager(nil, Config{Port: 0, DiscoveryPort: -1, DeviceID: "p-a", DeviceName: "Host-A"}, RuntimeOptions{SelfID: "p-a"}, ManagerCallbacks{
		OnProbeUpdated: func() { probeNotifies.Add(1) },
	})
	mgrB := NewManager(nil, Config{Port: 0, DiscoveryPort: -1, DeviceID: "p-b", DeviceName: "Host-B"}, RuntimeOptions{SelfID: "p-b"}, ManagerCallbacks{})
	if err := mgrA.Start(); err != nil {
		t.Fatal(err)
	}
	defer mgrA.Stop()
	if err := mgrB.Start(); err != nil {
		t.Fatal(err)
	}
	defer mgrB.Stop()

	code, _, err := mgrB.StartPairing(DefaultPairingTTL)
	if err != nil {
		t.Fatal(err)
	}
	peerOnline, err := mgrA.PairWithPeer(fmt.Sprintf("127.0.0.1:%d", mgrB.ListenPort()), code)
	if err != nil {
		t.Fatal(err)
	}
	mgrA.UpsertTrustedPeer(peerOnline)

	// UnpairedDiscoveredPeers excludes already-trusted peers.
	nowMs := time.Now().UnixMilli()
	mgrA.svc.mu.Lock()
	mgrA.svc.discovered[peerOnline.DeviceID] = DiscoveredPeer{DeviceID: peerOnline.DeviceID, DeviceName: "Host-B", Addr: peerOnline.Addr, LastSeen: nowMs}
	mgrA.svc.discovered["p-new"] = DiscoveredPeer{DeviceID: "p-new", DeviceName: "New-Mac", Addr: "192.168.1.99:19847", LastSeen: nowMs}
	mgrA.svc.mu.Unlock()
	unpaired := mgrA.UnpairedDiscoveredPeers()
	if len(unpaired) != 1 || unpaired[0].DeviceID != "p-new" {
		t.Fatalf("expected only unpaired discovered peer p-new, got %+v", unpaired)
	}

	// Direct PingPeer updates probe cache automatically.
	if _, err := mgrA.PingPeer(peerOnline); err != nil {
		t.Fatalf("PingPeer: %v", err)
	}
	if got := mgrA.PeerProbeStatus(peerOnline.DeviceID); got.Status != PeerOnline || got.LatencyMs <= 0 {
		t.Fatalf("expected PingPeer to populate online probe cache, got %+v", got)
	}
	mgrA.ResetPeerProbes()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	offlineAddr := ln.Addr().String()
	_ = ln.Close()
	peerOffline := TrustedPeer{DeviceID: "p-off", DeviceName: "Offline", Addr: offlineAddr, KeyBase64: peerOnline.KeyBase64}
	mgrA.UpsertTrustedPeer(peerOffline)

	mgrA.ProbePeers(false)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if mgrA.PeerProbeStatus(peerOnline.DeviceID).Status == PeerOnline &&
			mgrA.PeerProbeStatus(peerOffline.DeviceID).Status == PeerOffline {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if got := mgrA.PeerProbeStatus(peerOnline.DeviceID); got.Status != PeerOnline || got.LatencyMs <= 0 {
		t.Fatalf("expected online peer cached with positive latency, got %+v", got)
	}
	if got := mgrA.PeerProbeStatus(peerOffline.DeviceID); got.Status != PeerOffline {
		t.Fatalf("expected offline peer cached, got %+v", got)
	}
	if probeNotifies.Load() == 0 {
		t.Fatalf("expected OnProbeUpdated callback fired")
	}

	// CancelPeerProbes clears provisional probing entries while preserving resolved results.
	mgrA.probes.setResult("p-pending", PeerProbing, 0, time.Time{})
	mgrA.CancelPeerProbes()
	if got := mgrA.PeerProbeStatus("p-pending").Status; got != PeerUnknown {
		t.Fatalf("expected provisional probing cleared on cancel, got %v", got)
	}
	if got := mgrA.PeerProbeStatus(peerOnline.DeviceID).Status; got != PeerOnline {
		t.Fatalf("expected resolved online status kept on cancel, got %v", got)
	}

	// Non-forced ProbePeers does not cancel or restart an already in-flight probe generation.
	mgrA.probes.setResult(peerOnline.DeviceID, PeerProbing, 0, time.Time{})
	mgrA.probes.mu.Lock()
	genBefore := mgrA.probes.gen
	mgrA.probes.mu.Unlock()
	mgrA.ProbePeers(false)
	mgrA.probes.mu.Lock()
	genAfter := mgrA.probes.gen
	mgrA.probes.mu.Unlock()
	if genAfter != genBefore {
		t.Fatalf("expected non-forced ProbePeers to keep in-flight probe gen=%d, got %d", genBefore, genAfter)
	}
	mgrA.probes.setResult(peerOnline.DeviceID, PeerOnline, 1, time.Now())

	// UpdateConfig drops probe entries for peers removed from TrustedPeers.
	if err := mgrA.UpdateConfig(Config{
		Port:          mgrA.ListenPort(),
		DiscoveryPort: -1,
		DeviceID:      "p-a",
		DeviceName:    "Host-A",
		TrustedPeers:  []TrustedPeer{peerOnline},
	}); err != nil {
		t.Fatal(err)
	}
	if got := mgrA.PeerProbeStatus(peerOffline.DeviceID).Status; got != PeerUnknown {
		t.Fatalf("expected UpdateConfig to prune removed peer probe, got %v", got)
	}

	// RemoveTrustedPeer drops its probe entry; Stop clears all cached probe states.
	mgrA.RemoveTrustedPeer(peerOnline.DeviceID)
	if got := mgrA.PeerProbeStatus(peerOnline.DeviceID).Status; got != PeerUnknown {
		t.Fatalf("expected removed peer probe cleared, got %v", got)
	}
	mgrA.Stop()
	if got := mgrA.PeerProbeStatus(peerOnline.DeviceID).Status; got != PeerUnknown {
		t.Fatalf("expected Stop to clear probe cache, got %v", got)
	}
}

func TestDiscoveryAnnounceOnPairingRenameAndStartProbe(t *testing.T) {
	discoveredA := make(chan DiscoveredPeer, 8)
	svcA := NewService(Config{
		Port:              0,
		DiscoveryBindAddr: "127.0.0.1:0",
		DeviceID:          "fast-a",
		DeviceName:        "Host-A",
		OnDiscovered:      func(dp DiscoveredPeer) { discoveredA <- dp },
	})
	if err := svcA.Start(); err != nil {
		t.Fatal(err)
	}
	defer svcA.Stop()

	svcB := NewService(Config{
		Port:              0,
		DiscoveryBindAddr: "127.0.0.1:0",
		DiscoveryTargets:  []string{svcA.DiscoveryAddr()},
		DeviceID:          "fast-b",
		DeviceName:        "Mac-B",
	})
	if err := svcB.Start(); err != nil {
		t.Fatal(err)
	}
	defer svcB.Stop()

	waitFor := func(ch <-chan DiscoveredPeer, desc string, pred func(DiscoveredPeer) bool) DiscoveredPeer {
		t.Helper()
		deadline := time.After(2 * time.Second)
		for {
			select {
			case dp := <-ch:
				if pred(dp) {
					return dp
				}
			case <-deadline:
				t.Fatalf("timed out waiting for %s", desc)
			}
		}
	}

	// 1. StartPairing immediately announces Pairing=true and DeviceName to listening peers.
	if _, _, err := svcB.StartPairing(DefaultPairingTTL); err != nil {
		t.Fatal(err)
	}
	dp := waitFor(discoveredA, "pairing start announce", func(dp DiscoveredPeer) bool {
		return dp.DeviceID == "fast-b" && dp.Pairing && dp.DeviceName == "Mac-B"
	})
	if dp.DeviceName != "Mac-B" {
		t.Fatalf("unexpected pairing peer: %+v", dp)
	}

	// 2. Renaming local DeviceName while pairing immediately broadcasts the new name.
	if err := svcB.UpdateConfig(Config{
		Port:              0,
		DiscoveryBindAddr: "127.0.0.1:0",
		DiscoveryTargets:  []string{svcA.DiscoveryAddr()},
		DeviceID:          "fast-b",
		DeviceName:        "Studio-Mac",
	}); err != nil {
		t.Fatal(err)
	}
	waitFor(discoveredA, "rename announce", func(dp DiscoveredPeer) bool {
		return dp.DeviceID == "fast-b" && dp.DeviceName == "Studio-Mac"
	})

	// 3. StopPairing immediately announces Pairing=false.
	svcB.StopPairing()
	waitFor(discoveredA, "pairing stop announce", func(dp DiscoveredPeer) bool {
		return dp.DeviceID == "fast-b" && !dp.Pairing
	})

	// 4. Starting a new service automatically probes targets and discovers peers with their display name
	// even when pairing is NOT active.
	discoveredC := make(chan DiscoveredPeer, 8)
	svcC := NewService(Config{
		Port:              0,
		DiscoveryBindAddr: "127.0.0.1:0",
		DiscoveryTargets:  []string{svcB.DiscoveryAddr()},
		DeviceID:          "fast-c",
		DeviceName:        "Host-C",
		OnDiscovered:      func(dp DiscoveredPeer) { discoveredC <- dp },
	})
	if err := svcC.Start(); err != nil {
		t.Fatal(err)
	}
	defer svcC.Stop()
	waitFor(discoveredC, "startup probe discovery of B with name", func(dp DiscoveredPeer) bool {
		return dp.DeviceID == "fast-b" && dp.DeviceName == "Studio-Mac" && !dp.Pairing
	})

	// 5. Completing pairing automatically broadcasts Pairing=false to observers.
	code, _, err := svcB.StartPairing(DefaultPairingTTL)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(discoveredA, "re-opened pairing announce", func(dp DiscoveredPeer) bool {
		return dp.DeviceID == "fast-b" && dp.Pairing
	})
	if _, err := svcC.PairWithPeer(fmt.Sprintf("127.0.0.1:%d", svcB.ListenPort()), code); err != nil {
		t.Fatalf("pair C->B: %v", err)
	}
	waitFor(discoveredA, "pairing consumed announce", func(dp DiscoveredPeer) bool {
		return dp.DeviceID == "fast-b" && !dp.Pairing
	})
}

func TestPairedPeerRenameAnnouncePropagatesAndSanitizesName(t *testing.T) {
	// TrimLanDisplayName strips control chars, collapses whitespace, and caps at 64 runes.
	dirty := "  Office\r\n\t\x00Mac-" + strings.Repeat("好", 80)
	cleaned := store.TrimLanDisplayName(dirty)
	if strings.ContainsAny(cleaned, "\r\n\t\x00") || !strings.HasPrefix(cleaned, "Office Mac-") || utf8.RuneCountInString(cleaned) != 64 {
		t.Fatalf("unexpected cleaned display name: %q (runes=%d)", cleaned, utf8.RuneCountInString(cleaned))
	}

	updatedCh := make(chan TrustedPeer, 8)
	mgrA := NewManager(nil, Config{
		Port:              0,
		DiscoveryBindAddr: "127.0.0.1:0",
		DeviceID:          "ren-a",
		DeviceName:        "Host-A",
	}, RuntimeOptions{SelfID: "ren-a"}, ManagerCallbacks{
		OnPeerUpdated: func(p TrustedPeer) { updatedCh <- p },
	})
	if err := mgrA.Start(); err != nil {
		t.Fatal(err)
	}
	defer mgrA.Stop()

	mgrB := NewManager(nil, Config{
		Port:              0,
		DiscoveryBindAddr: "127.0.0.1:0",
		DiscoveryTargets:  []string{mgrA.Service().DiscoveryAddr()},
		DeviceID:          "ren-b",
		DeviceName:        "Old-B",
	}, RuntimeOptions{SelfID: "ren-b"}, ManagerCallbacks{})
	if err := mgrB.Start(); err != nil {
		t.Fatal(err)
	}
	defer mgrB.Stop()

	code, _, err := mgrB.StartPairing(DefaultPairingTTL)
	if err != nil {
		t.Fatal(err)
	}
	peerB, err := mgrA.PairWithPeer(fmt.Sprintf("127.0.0.1:%d", mgrB.ListenPort()), code)
	if err != nil {
		t.Fatal(err)
	}
	mgrA.UpsertTrustedPeer(peerB)

	// Drain any initial update events before triggering rename.
	for len(updatedCh) > 0 {
		<-updatedCh
	}

	if err := mgrB.UpdateConfig(Config{
		Port:              mgrB.ListenPort(),
		DiscoveryBindAddr: "127.0.0.1:0",
		DiscoveryTargets:  []string{mgrA.Service().DiscoveryAddr()},
		DeviceID:          "ren-b",
		DeviceName:        "New\nStudio\x07B",
		TrustedPeers:      mgrB.TrustedPeers(),
	}); err != nil {
		t.Fatal(err)
	}

	deadline := time.After(2 * time.Second)
	for {
		select {
		case p := <-updatedCh:
			if p.DeviceID == "ren-b" && p.DeviceName == "New StudioB" {
				cur, ok := mgrA.Service().Peer("ren-b")
				if !ok || cur.DeviceName != "New StudioB" {
					t.Fatalf("expected service peer updated to New StudioB, got %+v (ok=%v)", cur, ok)
				}
				return
			}
		case <-deadline:
			t.Fatalf("timed out waiting for paired peer rename propagation via OnPeerUpdated")
		}
	}
}
