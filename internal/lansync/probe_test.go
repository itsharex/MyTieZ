package lansync

import (
	"fmt"
	"net"
	"sync/atomic"
	"testing"
	"time"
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

	// RemoveTrustedPeer drops its probe entry; Stop clears all cached probe states.
	mgrA.RemoveTrustedPeer(peerOffline.DeviceID)
	if got := mgrA.PeerProbeStatus(peerOffline.DeviceID).Status; got != PeerUnknown {
		t.Fatalf("expected removed peer probe cleared, got %v", got)
	}
	mgrA.Stop()
	if got := mgrA.PeerProbeStatus(peerOnline.DeviceID).Status; got != PeerUnknown {
		t.Fatalf("expected Stop to clear probe cache, got %v", got)
	}
}
