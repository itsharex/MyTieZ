package lansync

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestNormalizePeerAddr(t *testing.T) {
	cases := [][2]string{
		{"192.168.1.10", "192.168.1.10:19847"},
		{"http://192.168.1.11:20000/", "192.168.1.11:20000"},
		{"10.0.0.5:19847", "10.0.0.5:19847"},
		{"", ""},
	}
	for _, tc := range cases {
		if got := NormalizePeerAddr(tc[0], DefaultPort); got != tc[1] {
			t.Fatalf("NormalizePeerAddr(%q) = %q, want %q", tc[0], got, tc[1])
		}
	}
}

func TestNormalizeTextAndPrivateIP(t *testing.T) {
	if got := NormalizeText("a\r\nb\rc\n"); got != "a\nb\nc\n" {
		t.Fatalf("NormalizeText = %q, want %q", got, "a\nb\nc\n")
	}
	if !IsPrivateOrLocalIP(net.ParseIP("192.168.1.5")) || !IsPrivateOrLocalIP(net.ParseIP("127.0.0.1")) {
		t.Fatalf("expected RFC1918 and loopback to be allowed")
	}
	if IsPrivateOrLocalIP(net.ParseIP("8.8.8.8")) {
		t.Fatalf("expected public IP 8.8.8.8 to be rejected")
	}
	if isRemoteAddrAllowed("8.8.8.8:12345") {
		t.Fatalf("expected public RemoteAddr to be rejected")
	}
	if !isRemoteAddrAllowed("10.0.0.8:5555") {
		t.Fatalf("expected private RemoteAddr to be allowed")
	}
}

func TestPairingEncryptedPushAndSecurity(t *testing.T) {
	recB := make(chan Payload, 4)
	pairedHost := make(chan TrustedPeer, 1)

	svcA := NewService(Config{
		Port:          0,
		DiscoveryPort: -1,
		DeviceID:      "dev-a",
		DeviceName:    "Win-A",
	})
	svcB := NewService(Config{
		Port:          0,
		DiscoveryPort: -1,
		DeviceID:      "dev-b",
		DeviceName:    "Mac-B",
		OnReceive:     func(p Payload) { recB <- p },
		OnPaired:      func(p TrustedPeer) { pairedHost <- p },
		OnLatestSeq: func() int64 {
			return 42
		},
		OnListSince: func(afterSeq int64, limit int) []Payload {
			if afterSeq >= 42 {
				return nil
			}
			return []Payload{
				{Seq: 41, Kind: "text", Content: "older-item"},
				{Seq: 42, Kind: "text", Content: "latest-item"},
			}
		},
	})
	if err := svcA.Start(); err != nil {
		t.Fatalf("start A: %v", err)
	}
	defer svcA.Stop()
	if err := svcB.Start(); err != nil {
		t.Fatalf("start B: %v", err)
	}
	defer svcB.Stop()

	// 1. /health exposes only protocol and pairing state (no hostname/device_id).
	resp, err := http.Get("http://" + svcB.Addr() + "/health")
	if err != nil {
		t.Fatalf("GET /health: %v", err)
	}
	var h HealthResponse
	err = json.NewDecoder(resp.Body).Decode(&h)
	_ = resp.Body.Close()
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("decode /health (status=%d): %v", resp.StatusCode, err)
	}
	if h.Protocol != protocolVersion || h.Pairing {
		t.Fatalf("unexpected health response: %+v", h)
	}

	// 2. Pairing fails when window is closed.
	if _, err := svcA.PairWithPeer(svcB.Addr(), "123456"); err != ErrPairingClosed {
		t.Fatalf("expected ErrPairingClosed, got %v", err)
	}

	// 3. Open 60s pairing window, wrong code fails, correct code succeeds once.
	code, _, err := svcB.StartPairing(DefaultPairingTTL)
	if err != nil {
		t.Fatalf("StartPairing: %v", err)
	}
	wrongCode := "000000"
	if code == wrongCode {
		wrongCode = "999999"
	}
	if _, err := svcA.PairWithPeer(svcB.Addr(), wrongCode); err != ErrInvalidCode {
		t.Fatalf("expected ErrInvalidCode, got %v", err)
	}

	peerB, err := svcA.PairWithPeer(svcB.Addr(), code)
	if err != nil {
		t.Fatalf("PairWithPeer: %v", err)
	}
	if peerB.DeviceID != "dev-b" || peerB.DeviceName != "Mac-B" || peerB.KeyBase64 == "" {
		t.Fatalf("unexpected paired peer B: %+v", peerB)
	}
	select {
	case peerA := <-pairedHost:
		if peerA.DeviceID != "dev-a" || peerA.KeyBase64 != peerB.KeyBase64 {
			t.Fatalf("mismatched derived keys or peer info: host=%+v client=%+v", peerA, peerB)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for OnPaired callback")
	}

	// Pairing window is one-time and closed after success.
	if _, err := svcA.PairWithPeer(svcB.Addr(), code); err != ErrPairingClosed {
		t.Fatalf("expected one-time pairing window to close, got %v", err)
	}

	// 4. Authenticated ping succeeds.
	pingRes, err := svcA.PingPeer(peerB)
	if err != nil {
		t.Fatalf("PingPeer: %v", err)
	}
	if pingRes.DeviceID != "dev-b" || pingRes.LatestSeq != 42 {
		t.Fatalf("unexpected PingResponse: %+v", pingRes)
	}

	// 5. Encrypted binary push (text + image raw bytes).
	imgBytes := []byte{0x89, 0x50, 0x4e, 0x47, 1, 2, 3, 4}
	if err := svcA.Push(Payload{
		Seq:        7,
		Kind:       "image",
		ImageBytes: imgBytes,
	}); err != nil {
		t.Fatalf("Push image: %v", err)
	}
	select {
	case got := <-recB:
		if got.OriginDeviceID != "dev-a" || got.Kind != "image" || got.Seq != 7 || !bytes.Equal(got.ImageBytes, imgBytes) {
			t.Fatalf("unexpected received image payload: %+v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for encrypted image push")
	}

	// 6. Oversize payload returns ErrPayloadTooLarge.
	oversize := make([]byte, maxPayloadBytes+10)
	if err := svcA.Push(Payload{Kind: "image", ImageBytes: oversize}); err != ErrPayloadTooLarge {
		t.Fatalf("expected ErrPayloadTooLarge, got %v", err)
	}

	// 7. Authenticated FetchSince returns encrypted batch.
	sinceItems, err := svcA.FetchSince(peerB, 40, 20)
	if err != nil {
		t.Fatalf("FetchSince: %v", err)
	}
	if len(sinceItems) != 2 || sinceItems[0].Seq != 41 || sinceItems[1].Content != "latest-item" {
		t.Fatalf("unexpected FetchSince items: %+v", sinceItems)
	}

	// 8. Revoking peer immediately causes 401 Unauthorized.
	svcB.RemoveTrustedPeer("dev-a")
	if _, err := svcA.PingPeer(peerB); err != ErrUnauthorized {
		t.Fatalf("expected ErrUnauthorized after revoke, got %v", err)
	}
}

func TestReplayAndTimestampAndBruteForceProtection(t *testing.T) {
	key, _ := randomBytes(aes256KeySize)
	svc := NewService(Config{
		DeviceID: "host",
		TrustedPeers: []TrustedPeer{
			{DeviceID: "client", KeyBase64: base64.StdEncoding.EncodeToString(key)},
		},
	})

	plain, err := encodePayloadBinary(Payload{
		OriginDeviceID: "client",
		OriginName:     "Client",
		Kind:           "text",
		Content:        "hello",
		CreatedAt:      time.Now().UnixMilli(),
	})
	if err != nil {
		t.Fatal(err)
	}
	aead, err := newAEAD(key)
	if err != nil {
		t.Fatal(err)
	}
	hdr := make(http.Header)
	ct, nonceB64, err := sealEnvelope(hdr, aead, "client", "push|client", plain, time.Now().UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	ts := hdr.Get(headerTimestamp)

	doPush := func(remoteAddr, reqTS string) int {
		req := httptest.NewRequest(http.MethodPost, "/sync/push", bytes.NewReader(ct))
		req.RemoteAddr = remoteAddr
		req.Header.Set(headerDeviceID, "client")
		req.Header.Set(headerTimestamp, reqTS)
		req.Header.Set(headerNonce, nonceB64)
		w := httptest.NewRecorder()
		svc.handlePush(w, req)
		return w.Code
	}

	// Public IP rejected with 403.
	if code := doPush("8.8.8.8:1234", ts); code != http.StatusForbidden {
		t.Fatalf("expected 403 for public IP, got %d", code)
	}
	// Expired timestamp (>5m) rejected with 401.
	oldTS := strconv.FormatInt(time.Now().Add(-10*time.Minute).UnixMilli(), 10)
	if code := doPush("127.0.0.1:1234", oldTS); code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for stale timestamp, got %d", code)
	}
	// Fresh request succeeds.
	if code := doPush("127.0.0.1:1234", ts); code != http.StatusOK {
		t.Fatalf("expected 200 for valid push, got %d", code)
	}
	// Exact replay rejected with 401.
	if code := doPush("127.0.0.1:1234", ts); code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for replayed push, got %d", code)
	}

	// Brute-force pairing closes window after maxPairingFailures attempts.
	_, _, err = svc.StartPairing(DefaultPairingTTL)
	if err != nil {
		t.Fatal(err)
	}
	cPriv, _ := newX25519Key()
	cPub := base64.StdEncoding.EncodeToString(cPriv.PublicKey().Bytes())
	cNonce := base64.StdEncoding.EncodeToString(make([]byte, 16))
	for i := 0; i < maxPairingFailures; i++ {
		body := []byte(`{"device_id":"intruder","device_name":"X","pub_key":"` + cPub + `","nonce":"` + cNonce + `","proof":"AAAA"}`)
		req := httptest.NewRequest(http.MethodPost, "/pair", bytes.NewReader(body))
		req.RemoteAddr = "127.0.0.1:1234"
		w := httptest.NewRecorder()
		svc.handlePair(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: expected 401, got %d", i+1, w.Code)
		}
	}
	if _, _, active := svc.PairingStatus(); active {
		t.Fatalf("expected pairing window to lock after %d failures", maxPairingFailures)
	}
}

func TestDiscoveryIPRefreshAndCatchUp(t *testing.T) {
	caughtUp := make(chan Payload, 4)
	discovered := make(chan DiscoveredPeer, 4)

	svcB := NewService(Config{
		Port:              0,
		DiscoveryBindAddr: "127.0.0.1:0",
		DeviceID:          "dev-b",
		DeviceName:        "Mac-B",
		OnLatestSeq:       func() int64 { return 11 },
		OnListSince: func(afterSeq int64, limit int) []Payload {
			if afterSeq >= 11 {
				return nil
			}
			return []Payload{
				{Seq: 10, Kind: "text", Content: "missed-1"},
				{Seq: 11, Kind: "text", Content: "missed-2"},
			}
		},
	})
	if err := svcB.Start(); err != nil {
		t.Fatalf("start B: %v", err)
	}
	defer svcB.Stop()

	svcA := NewService(Config{
		Port:              0,
		DiscoveryBindAddr: "127.0.0.1:0",
		DiscoveryTargets:  []string{svcB.DiscoveryAddr()},
		DeviceID:          "dev-a",
		DeviceName:        "Win-A",
		OnCatchUpReceive:  func(p Payload) { caughtUp <- p },
		OnDiscovered:      func(dp DiscoveredPeer) { discovered <- dp },
	})
	if err := svcA.Start(); err != nil {
		t.Fatalf("start A: %v", err)
	}
	defer svcA.Stop()

	// 1. Open pairing on B and trigger event-driven discovery from A.
	code, _, err := svcB.StartPairing(DefaultPairingTTL)
	if err != nil {
		t.Fatal(err)
	}
	svcA.TriggerDiscovery()
	select {
	case dp := <-discovered:
		if dp.DeviceID != "dev-b" || !dp.Pairing || dp.DeviceName != "Mac-B" {
			t.Fatalf("unexpected discovered peer: %+v", dp)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for UDP discovery")
	}

	// 2. Pair A with B, then simulate DHCP IP change by setting a stale address on A.
	peerB, err := svcA.PairWithPeer(svcB.Addr(), code)
	if err != nil {
		t.Fatalf("PairWithPeer: %v", err)
	}
	peerB.Addr = "127.0.0.1:1" // stale unreachable address
	peerB.LastSeq = 9
	svcA.UpsertTrustedPeer(peerB)

	// 3. Configure B to announce back to A's discovery port; A should verify via HMAC ping,
	// refresh B's address, and pull seq 10 & 11 via catch-up callback.
	svcB.mu.Lock()
	svcB.cfg.DiscoveryTargets = []string{svcA.DiscoveryAddr()}
	svcB.mu.Unlock()
	svcB.AnnounceOnline()

	got := make([]Payload, 0, 2)
	deadline := time.After(3 * time.Second)
	for len(got) < 2 {
		select {
		case p := <-caughtUp:
			got = append(got, p)
		case <-deadline:
			t.Fatalf("timed out waiting for catch-up items, got %d: %+v", len(got), got)
		}
	}
	if got[0].Seq != 10 || got[0].Content != "missed-1" || got[1].Seq != 11 || got[1].Content != "missed-2" {
		t.Fatalf("unexpected catch-up sequence: %+v", got)
	}

	// Verify A refreshed B's IP address after HMAC verification.
	wantRefreshed := net.JoinHostPort("127.0.0.1", strconv.Itoa(svcB.ListenPort()))
	peers := svcA.TrustedPeers()
	if len(peers) != 1 || peers[0].Addr != wantRefreshed {
		t.Fatalf("expected refreshed addr %q, got %+v", wantRefreshed, peers)
	}
}

func TestPingRejectsUnauthenticatedServerResponse(t *testing.T) {
	// Simulate a rogue LAN server spoofing /sync/ping without knowing the shared key.
	rogue := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"device_id":"dev-b","device_name":"Fake-B","protocol":"mytiez-lan-v2","latest_seq":999}`))
	}))
	defer rogue.Close()

	key, _ := randomBytes(aes256KeySize)
	svc := NewService(Config{DeviceID: "dev-a"})
	peer := TrustedPeer{
		DeviceID:  "dev-b",
		Addr:      rogue.Listener.Addr().String(),
		KeyBase64: base64.StdEncoding.EncodeToString(key),
	}
	if _, err := svc.PingPeer(peer); err != ErrUnauthorized {
		t.Fatalf("expected ErrUnauthorized for unsigned ping response, got %v", err)
	}
}

func TestConcurrentPairConsumesWindowOnce(t *testing.T) {
	host := NewService(Config{Port: 0, DiscoveryPort: -1, DeviceID: "host", DeviceName: "Host"})
	if err := host.Start(); err != nil {
		t.Fatalf("start host: %v", err)
	}
	defer host.Stop()

	code, _, err := host.StartPairing(DefaultPairingTTL)
	if err != nil {
		t.Fatal(err)
	}

	var successes atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			cli := NewService(Config{DeviceID: "cli-" + strconv.Itoa(idx), DeviceName: "Cli"})
			if _, err := cli.PairWithPeer(host.Addr(), code); err == nil {
				successes.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if got := successes.Load(); got != 1 {
		t.Fatalf("expected exactly 1 successful pairing from concurrent attempts, got %d", got)
	}
}

func TestEncodePayloadBatchSkipsOversizeAndUpdatesCount(t *testing.T) {
	oversize := make([]byte, maxPayloadBytes+64)
	batch, err := encodePayloadBatchBinary([]Payload{
		{Seq: 1, Kind: "image", ImageBytes: oversize},
		{Seq: 2, Kind: "text", Content: "ok-after-oversize"},
	})
	if err != nil {
		t.Fatalf("encodePayloadBatchBinary: %v", err)
	}
	decoded, err := decodePayloadBatchBinary(batch)
	if err != nil {
		t.Fatalf("decodePayloadBatchBinary: %v", err)
	}
	if len(decoded) != 1 || decoded[0].Seq != 2 || decoded[0].Content != "ok-after-oversize" {
		t.Fatalf("unexpected decoded batch: %+v", decoded)
	}
}

func TestSendSnapshotMultiChunkEncrypted(t *testing.T) {
	received := make(chan HistorySnapshot, 1)
	host := NewService(Config{
		Port:              0,
		DiscoveryPort:     -1,
		DeviceID:          "snap-host",
		DeviceName:        "SnapHost",
		OnSnapshotReceive: func(s HistorySnapshot) { received <- s },
	})
	if err := host.Start(); err != nil {
		t.Fatalf("start host: %v", err)
	}
	defer host.Stop()

	cli := NewService(Config{Port: 0, DiscoveryPort: -1, DeviceID: "snap-cli", DeviceName: "SnapCli"})
	if err := cli.Start(); err != nil {
		t.Fatalf("start cli: %v", err)
	}
	defer cli.Stop()

	code, _, err := host.StartPairing(DefaultPairingTTL)
	if err != nil {
		t.Fatal(err)
	}
	peerHost, err := cli.PairWithPeer(host.Addr(), code)
	if err != nil {
		t.Fatalf("pair: %v", err)
	}

	// Build a >600 KiB payload so it spans 3 encrypted chunks (256 KiB each).
	payload := make([]byte, 620*1024)
	for i := range payload {
		payload[i] = byte((i*31 + 7) & 0xff)
	}
	srcPath := t.TempDir() + "/history.zip"
	if err := os.WriteFile(srcPath, payload, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := cli.SendSnapshot(peerHost, srcPath); err != nil {
		t.Fatalf("SendSnapshot: %v", err)
	}
	select {
	case snap := <-received:
		defer os.Remove(snap.ZipPath)
		if snap.OriginDeviceID != "snap-cli" || snap.ByteSize != int64(len(payload)) {
			t.Fatalf("unexpected snapshot meta: %+v", snap)
		}
		got, err := os.ReadFile(snap.ZipPath)
		if err != nil {
			t.Fatalf("read received snapshot: %v", err)
		}
		if !bytes.Equal(got, payload) {
			t.Fatalf("decrypted snapshot bytes mismatch")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for snapshot")
	}

	// Untrusted key must fail with ErrUnauthorized.
	badKey, _ := randomBytes(aes256KeySize)
	badPeer := peerHost
	badPeer.KeyBase64 = base64.StdEncoding.EncodeToString(badKey)
	if err := cli.SendSnapshot(badPeer, srcPath); err != ErrUnauthorized {
		t.Fatalf("expected ErrUnauthorized for bad key, got %v", err)
	}
}

func TestSnapshotUnauthDoesNotPolluteNoncesAndFullCacheRejects(t *testing.T) {
	key, _ := randomBytes(aes256KeySize)
	svc := NewService(Config{
		DeviceID: "host",
		TrustedPeers: []TrustedPeer{
			{DeviceID: "client", KeyBase64: base64.StdEncoding.EncodeToString(key)},
		},
		OnSnapshotReceive: func(HistorySnapshot) {},
	})

	// Unauthenticated forged snapshot must return 401 and NOT write into nonce cache.
	nonce, _ := randomBytes(gcmNonceSize)
	req := httptest.NewRequest(http.MethodPost, "/sync/snapshot", bytes.NewReader([]byte{0, 0, 0, 0, 16, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}))
	req.RemoteAddr = "127.0.0.1:1234"
	req.Header.Set(headerDeviceID, "client")
	req.Header.Set(headerTimestamp, strconv.FormatInt(time.Now().UnixMilli(), 10))
	req.Header.Set(headerNonce, base64.StdEncoding.EncodeToString(nonce))
	w := httptest.NewRecorder()
	svc.handleSnapshot(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for forged snapshot, got %d", w.Code)
	}
	svc.mu.RLock()
	cacheLen := len(svc.nonces)
	svc.mu.RUnlock()
	if cacheLen != 0 {
		t.Fatalf("expected nonce cache to remain empty after unauth snapshot, got %d", cacheLen)
	}

	// Full nonce cache with unexpired entries must reject rather than clear existing entries.
	now := time.Now()
	for i := range nonceCacheMaxSize {
		if !svc.checkAndMarkNonce("client", "n-"+strconv.Itoa(i), now) {
			t.Fatalf("expected nonce %d to be accepted", i)
		}
	}
	if svc.checkAndMarkNonce("client", "overflow", now) {
		t.Fatalf("expected overflow nonce to be rejected when cache is full")
	}
	if svc.checkAndMarkNonce("client", "n-0", now) {
		t.Fatalf("expected existing nonce n-0 to still be rejected (cache not cleared)")
	}
}

func TestDecodePayloadBatchStrictCount(t *testing.T) {
	frame, err := encodePayloadBinary(Payload{Seq: 1, Kind: "text", Content: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	// Declared count=0 with trailing frame must fail.
	bad := make([]byte, 4)
	bad = binary.BigEndian.AppendUint32(bad, uint32(len(frame)))
	bad = append(bad, frame...)
	if _, err := decodePayloadBatchBinary(bad); err == nil {
		t.Fatalf("expected trailing bytes error for count=0 with extra frame")
	}
	// Declared count=2 with only 1 frame must fail.
	binary.BigEndian.PutUint32(bad[0:4], 2)
	if _, err := decodePayloadBatchBinary(bad); err == nil {
		t.Fatalf("expected truncated error for count=2 with 1 frame")
	}
}

func TestClientBypassesProxyAndBlocksRedirect(t *testing.T) {
	// Configure an unreachable proxy; LAN client must still connect directly to loopback.
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")

	host := NewService(Config{Port: 0, DiscoveryPort: -1, DeviceID: "host", DeviceName: "Host"})
	if err := host.Start(); err != nil {
		t.Fatal(err)
	}
	defer host.Stop()
	cli := NewService(Config{Port: 0, DiscoveryPort: -1, DeviceID: "cli", DeviceName: "Cli"})
	if err := cli.Start(); err != nil {
		t.Fatal(err)
	}
	defer cli.Stop()

	code, _, err := host.StartPairing(DefaultPairingTTL)
	if err != nil {
		t.Fatal(err)
	}
	peer, err := cli.PairWithPeer(host.Addr(), code)
	if err != nil {
		t.Fatalf("PairWithPeer failed under HTTP_PROXY: %v", err)
	}
	if _, err := cli.PingPeer(peer); err != nil {
		t.Fatalf("PingPeer failed under HTTP_PROXY: %v", err)
	}

	// Redirect responses must NOT be followed.
	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://"+host.Addr()+"/sync/ping", http.StatusFound)
	}))
	defer redir.Close()
	redirPeer := peer
	redirPeer.Addr = redir.Listener.Addr().String()
	if _, err := cli.PingPeer(redirPeer); err == nil {
		t.Fatalf("expected redirect response to be rejected")
	}
}

func TestPaginatedCatchUpAndUpdateConfigPreservesPeerState(t *testing.T) {
	const totalItems = 45
	var gotMu sync.Mutex
	gotSeqs := make([]int64, 0, totalItems)
	done := make(chan struct{})

	host := NewService(Config{
		Port:          0,
		DiscoveryPort: -1,
		DeviceID:      "page-host",
		DeviceName:    "Host",
		OnLatestSeq:   func() int64 { return totalItems },
		OnListSince: func(afterSeq int64, limit int) []Payload {
			if afterSeq >= totalItems {
				return nil
			}
			var out []Payload
			for seq := afterSeq + 1; seq <= totalItems && len(out) < limit; seq++ {
				out = append(out, Payload{Seq: seq, Kind: "text", Content: "item-" + strconv.FormatInt(seq, 10)})
			}
			return out
		},
	})
	if err := host.Start(); err != nil {
		t.Fatal(err)
	}
	defer host.Stop()

	cli := NewService(Config{
		Port:          0,
		DiscoveryPort: -1,
		DeviceID:      "page-cli",
		DeviceName:    "Cli",
		OnCatchUpReceive: func(p Payload) {
			gotMu.Lock()
			gotSeqs = append(gotSeqs, p.Seq)
			if len(gotSeqs) == totalItems {
				close(done)
			}
			gotMu.Unlock()
		},
	})
	if err := cli.Start(); err != nil {
		t.Fatal(err)
	}
	defer cli.Stop()

	code, _, err := host.StartPairing(DefaultPairingTTL)
	if err != nil {
		t.Fatal(err)
	}
	peerHost, err := cli.PairWithPeer(host.Addr(), code)
	if err != nil {
		t.Fatal(err)
	}
	cli.CatchUpAllPeers()

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		gotMu.Lock()
		n := len(gotSeqs)
		gotMu.Unlock()
		t.Fatalf("timed out waiting for paginated catch-up: got %d/%d", n, totalItems)
	}

	// Wait for verifyAndCatchUpPeer to commit the final page cursor after delivering OnCatchUpReceive.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		peers := cli.TrustedPeers()
		if len(peers) == 1 && peers[0].LastSeq == totalItems && peers[0].Addr != "" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	// UpdateConfig with stale peer metadata (same key) must preserve runtime LastSeq & Addr.
	stalePeer := TrustedPeer{
		DeviceID:  peerHost.DeviceID,
		KeyBase64: peerHost.KeyBase64,
		LastSeq:   0,
		LastSeen:  0,
	}
	if err := cli.UpdateConfig(Config{
		Port:          0,
		DiscoveryPort: -1,
		DeviceID:      "page-cli",
		DeviceName:    "Cli",
		TrustedPeers:  []TrustedPeer{stalePeer},
	}); err != nil {
		t.Fatal(err)
	}
	peers := cli.TrustedPeers()
	if len(peers) != 1 || peers[0].LastSeq != totalItems || peers[0].Addr == "" {
		t.Fatalf("expected UpdateConfig to preserve LastSeq=%d and Addr, got %+v", totalItems, peers)
	}
}
