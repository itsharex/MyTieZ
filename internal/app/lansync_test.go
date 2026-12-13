package app

import (
	"fmt"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"mytiez/internal/lansync"
	"mytiez/internal/store"
	"mytiez/locales"

	"github.com/egoist/mygo/ui"
)

func startTestLanSync(t *testing.T, a *clipApp, deviceID, deviceName string) {
	t.Helper()
	a.settings.LanSyncEnabled = true
	a.settings.LanSyncDeviceID = deviceID
	a.lanSync.mgr = lansync.NewManager(a.store, lansync.Config{
		Port:          0,
		DiscoveryPort: -1,
		DeviceID:      deviceID,
		DeviceName:    deviceName,
	}, a.lanSyncRuntimeOpts(), a.lanSyncCallbacks())
	if err := a.lanSync.mgr.Start(); err != nil {
		t.Fatalf("start %s: %v", deviceID, err)
	}
	t.Cleanup(a.stopLanSync)
}

func TestLanSyncAppRoundTripAndSettingsUI(t *testing.T) {
	stA, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer stA.Close()

	stB, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer stB.Close()

	a := newClipApp(stA, nil)
	b := newClipApp(stB, nil)
	startTestLanSync(t, a, "app-a", "App-A")
	startTestLanSync(t, b, "app-b", "App-B")

	// Pair A with B using 6-digit one-time pairing code.
	code, _, err := b.lanSync.mgr.StartPairing(lansync.DefaultPairingTTL)
	if err != nil {
		t.Fatalf("start pairing: %v", err)
	}
	addrB := fmt.Sprintf("127.0.0.1:%d", b.lanSync.mgr.ListenPort())
	peerB, err := a.lanSync.mgr.PairWithPeer(addrB, code)
	if err != nil {
		t.Fatalf("pair A->B: %v", err)
	}
	a.upsertTrustedPeer(peerB)

	itemA, err := stA.SaveText("lan synced note", store.SaveOptions{Deduplicate: true, MaxHistory: 50})
	if err != nil {
		t.Fatal(err)
	}
	a.pushItemToLanSync(itemA.ID)

	deadline := time.Now().Add(2 * time.Second)
	var itemsB []store.ClipItem
	for time.Now().Before(deadline) {
		itemsB, err = stB.List("", "", 10)
		if err == nil && len(itemsB) == 1 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if len(itemsB) != 1 || itemsB[0].Text != "lan synced note" {
		t.Fatalf("expected B to receive synced note, got %+v (err=%v)", itemsB, err)
	}
	if itemsB[0].OriginDeviceID != "app-a" {
		t.Fatalf("expected OriginDeviceID=app-a, got %q", itemsB[0].OriginDeviceID)
	}
	if !b.lanSync.mgr.WasRecentlyReceived(itemsB[0].Hash) {
		t.Fatalf("expected B to mark received hash to prevent re-broadcast loop")
	}

	// Verify multi-entry recent-hash buffer resists burst loop races.
	b.lanSync.mgr.MarkReceived("burst-1")
	b.lanSync.mgr.MarkReceived("burst-2")
	if !b.lanSync.mgr.WasRecentlyReceived("burst-1") || !b.lanSync.mgr.WasRecentlyReceived("burst-2") {
		t.Fatalf("expected both burst hashes to remain tracked in TTL set")
	}

	// Verify paused watcher stops outgoing push.
	a.clipWatch.paused = true
	itemPaused, err := stA.SaveText("paused-not-pushed", store.SaveOptions{Deduplicate: true, MaxHistory: 50})
	if err != nil {
		t.Fatal(err)
	}
	a.pushItemToLanSync(itemPaused.ID)
	time.Sleep(80 * time.Millisecond)
	if itemsCheck, _ := stB.List("", "", 10); len(itemsCheck) != 1 {
		t.Fatalf("expected paused device not to push outgoing items, got %d items on B", len(itemsCheck))
	}
	a.clipWatch.paused = false

	// Verify catch-up receive persists to history without overwriting the system clipboard.
	prevWriteFn := writeClipItemFn
	clipWrites := 0
	writeClipItemFn = func(store.ClipItem, bool) error {
		clipWrites++
		return nil
	}
	defer func() { writeClipItemFn = prevWriteFn }()
	b.lanSync.mgr.ReceiveCatchUp(lansync.Payload{
		Seq:            99,
		OriginDeviceID: "app-a",
		OriginName:     "App-A",
		Kind:           "text",
		Content:        "caught-up-only-history",
	})
	if clipWrites != 0 {
		t.Fatalf("expected catch-up receive not to overwrite clipboard, got %d writes", clipWrites)
	}
	if itemsAfterCatchUp, _ := stB.List("", "", 10); len(itemsAfterCatchUp) != 2 {
		t.Fatalf("expected catch-up item saved in history, got %d items", len(itemsAfterCatchUp))
	}

	// Verify LatestLocalID tracks highest local ID even after older item dedup or remote insert.
	itemA2, err := stA.SaveText("lan synced note 2", store.SaveOptions{Deduplicate: true, MaxHistory: 50})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := stA.SaveText("lan synced note", store.SaveOptions{Deduplicate: true, MaxHistory: 50}); err != nil {
		t.Fatal(err)
	}
	if _, err := stA.SaveText("from-remote", store.SaveOptions{Deduplicate: true, MaxHistory: 50, OriginDeviceID: "app-b", OriginDeviceName: "App-B"}); err != nil {
		t.Fatal(err)
	}
	if got, err := stA.LatestLocalID(true); err != nil || got != itemA2.ID {
		t.Fatalf("LatestLocalID() = (%d, %v), want %d", got, err, itemA2.ID)
	}

	// Verify Settings UI renders LAN sync top-level group cleanly with paired device list.
	a.settingsPage.open = true
	a.expanded.lanSync = true
	tt := ui.NewTester(a.view, panelWidth, panelHeight)
	tt.SetLocale("zh-Hans")
	tt.Frame()
}

func TestLanSyncSnapshotMergeOverwriteAndHeaderMenu(t *testing.T) {
	stA, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer stA.Close()
	stB, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer stB.Close()

	a := newClipApp(stA, nil)
	b := newClipApp(stB, nil)
	startTestLanSync(t, a, "snap-a", "Mac-A")
	startTestLanSync(t, b, "snap-b", "Win-B")

	code, _, err := b.lanSync.mgr.StartPairing(lansync.DefaultPairingTTL)
	if err != nil {
		t.Fatal(err)
	}
	peerB, err := a.lanSync.mgr.PairWithPeer(fmt.Sprintf("127.0.0.1:%d", b.lanSync.mgr.ListenPort()), code)
	if err != nil {
		t.Fatal(err)
	}
	a.upsertTrustedPeer(peerB)

	if _, err := stA.SaveText("history-a-1", store.SaveOptions{Deduplicate: true, MaxHistory: 50}); err != nil {
		t.Fatal(err)
	}
	if _, err := stA.SaveText("history-a-2", store.SaveOptions{Deduplicate: true, MaxHistory: 50}); err != nil {
		t.Fatal(err)
	}
	if _, err := stB.SaveText("local-b-only", store.SaveOptions{Deduplicate: true, MaxHistory: 50}); err != nil {
		t.Fatal(err)
	}

	// Send full history A -> B and wait for pending snapshot on B.
	a.sendAllHistoryToPeers(a.settings.LanSyncTrustedPeers)
	waitUntil := func(cond func() bool, msg string) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if cond() {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatal(msg)
	}
	waitUntil(func() bool { return b.lanSync.pendingSnap != nil }, "timed out waiting for pending snapshot on B")
	if b.lanSync.pendingSnap.ItemCount != 2 {
		t.Fatalf("expected pending snapshot ItemCount=2, got %d", b.lanSync.pendingSnap.ItemCount)
	}

	// Render header sync menu with pending snapshot open cleanly.
	b.lanSync.menuOpen = true
	tt := ui.NewTester(b.view, panelWidth, panelHeight)
	tt.SetLocale("zh-Hans")
	tt.Frame()
	tt.Frame()

	// Merge: B keeps local-b-only and imports A's 2 items (total 3).
	b.applyPendingLanSnapshot(false)
	waitUntil(func() bool {
		items, _ := stB.List("", "", 20)
		return !b.lanSync.applyingSnap && len(items) == 3
	}, "expected 3 items on B after merge")

	mergedItems, _ := stB.List("", "", 20)
	for _, it := range mergedItems {
		if it.Text == "history-a-1" || it.Text == "history-a-2" {
			if it.OriginDeviceID != "snap-a" || it.OriginDeviceName != "Mac-A" || it.SourcePath != "" {
				t.Fatalf("expected snapshot item %q stamped with sender origin and empty SourcePath, got %+v", it.Text, it)
			}
		}
		if it.Text == "local-b-only" && it.OriginDeviceID != "" {
			t.Fatalf("expected local-b-only to remain local, got %+v", it)
		}
	}

	// Send again (including an item that originated from snap-b) and Overwrite.
	if _, err := stA.SaveText("from-b-roundtrip", store.SaveOptions{
		Deduplicate: true, MaxHistory: 50,
		SourceApp: "wps.exe", SourcePath: "/foreign/wps",
		OriginDeviceID: "snap-b", OriginDeviceName: "Win-B",
	}); err != nil {
		t.Fatal(err)
	}
	waitUntil(func() bool { return !a.lanSync.sendingSnap }, "sender still busy")
	a.sendAllHistoryToPeers(a.settings.LanSyncTrustedPeers)
	waitUntil(func() bool { return b.lanSync.pendingSnap != nil }, "timed out waiting for 2nd snapshot")

	b.applyPendingLanSnapshot(true)
	waitUntil(func() bool {
		items, _ := stB.List("", "", 20)
		return !b.lanSync.applyingSnap && len(items) == 3
	}, "expected 3 items on B after overwrite")
	items, _ := stB.List("", "", 20)
	for _, it := range items {
		if it.Text == "local-b-only" {
			t.Fatalf("expected local-b-only removed after overwrite")
		}
		if it.Text == "from-b-roundtrip" && (it.OriginDeviceID != "" || it.OriginDeviceName != "") {
			t.Fatalf("expected self-origin item restored as local, got %+v", it)
		}
	}
}

func TestLanSyncSingleItemMutationEvents(t *testing.T) {
	stA, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer stA.Close()
	stB, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer stB.Close()

	a := newClipApp(stA, nil)
	b := newClipApp(stB, nil)
	startTestLanSync(t, a, "evt-a", "Win-A")
	startTestLanSync(t, b, "evt-b", "Mac-B")

	code, _, err := b.lanSync.mgr.StartPairing(lansync.DefaultPairingTTL)
	if err != nil {
		t.Fatal(err)
	}
	peerB, err := a.lanSync.mgr.PairWithPeer(fmt.Sprintf("127.0.0.1:%d", b.lanSync.mgr.ListenPort()), code)
	if err != nil {
		t.Fatal(err)
	}
	a.upsertTrustedPeer(peerB)
	for _, p := range b.lanSync.mgr.TrustedPeers() {
		p.Addr = fmt.Sprintf("127.0.0.1:%d", a.lanSync.mgr.ListenPort())
		b.upsertTrustedPeer(p)
	}

	waitUntil := func(cond func() bool, msg string) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if cond() {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatal(msg)
	}

	// Save a Windows CRLF multi-line item on A and push to B (B stores LF).
	itemA, err := stA.SaveText("line1\r\nline2", store.SaveOptions{Deduplicate: true, MaxHistory: 50})
	if err != nil {
		t.Fatal(err)
	}
	a.pushItemToLanSync(itemA.ID)
	waitUntil(func() bool {
		items, _ := stB.List("", "", 10)
		return len(items) == 1
	}, "expected B to receive CRLF item")

	// 1. Pin on A -> B becomes pinned.
	a.togglePin(itemA.ID)
	waitUntil(func() bool {
		items, _ := stB.List("", "", 10)
		return len(items) == 1 && items[0].Pinned
	}, "expected B item to become pinned")

	// 2. Add tag on B (LF hash) -> A (CRLF hash) receives the tag.
	itemsB, _ := stB.List("", "", 10)
	b.addTagToItem(itemsB[0], "work")
	waitUntil(func() bool {
		got, err := stA.GetByID(itemA.ID)
		return err == nil && len(got.Tags) == 1 && got.Tags[0] == "work"
	}, "expected A CRLF item to receive tag from B")

	// 3. Edit text on A -> B text updates.
	a.textEditor.itemID = itemA.ID
	a.textEditor.content = "edited-across-lan"
	a.saveTextEditor()
	waitUntil(func() bool {
		items, _ := stB.List("", "", 10)
		return len(items) == 1 && items[0].Text == "edited-across-lan"
	}, "expected B item text updated after edit on A")

	// 4. Delete edited item on B -> A deletes it too.
	itemsB, _ = stB.List("", "", 10)
	b.deleteItem(itemsB[0].ID)
	waitUntil(func() bool {
		items, _ := stA.List("", "", 10)
		return len(items) == 0
	}, "expected A item deleted after delete on B")

	// 5. RichText pin & delete events must also sync across devices (KindRichText = "rich_text").
	richA, err := stA.SaveText("wps rich note", store.SaveOptions{
		Deduplicate: true, MaxHistory: 50,
		HTML: "<p><b>wps rich note</b></p>", SourceApp: "wps.exe",
	})
	if err != nil {
		t.Fatal(err)
	}
	a.pushItemToLanSync(richA.ID)
	waitUntil(func() bool {
		items, _ := stB.List("", store.KindRichText, 10)
		return len(items) == 1 && items[0].Text == "wps rich note"
	}, "expected B to receive rich_text item")
	a.togglePin(richA.ID)
	waitUntil(func() bool {
		items, _ := stB.List("", store.KindRichText, 10)
		return len(items) == 1 && items[0].Pinned
	}, "expected B rich_text item to become pinned")
	richItemsB, _ := stB.List("", store.KindRichText, 10)
	b.deleteItem(richItemsB[0].ID)
	waitUntil(func() bool {
		items, _ := stA.List("", store.KindRichText, 10)
		return len(items) == 0
	}, "expected A rich_text item deleted after delete on B")

	// 6. Remote dedup echo must NOT overwrite an existing local item's origin.
	if _, err := stA.SaveText("local-echo-test", store.SaveOptions{
		Deduplicate: true, MaxHistory: 50,
		SourceApp: "baocode.exe", SourcePath: "/local/baocode.exe",
	}); err != nil {
		t.Fatal(err)
	}
	echoSaved, err := stA.SaveText("local-echo-test", store.SaveOptions{
		Deduplicate: true, MaxHistory: 50,
		OriginDeviceID: "evt-b", OriginDeviceName: "Mac-B",
	})
	if err != nil {
		t.Fatal(err)
	}
	if echoSaved.OriginDeviceID != "" || echoSaved.OriginDeviceName != "" || echoSaved.SourceApp != "baocode.exe" {
		t.Fatalf("expected dedup echo to preserve local origin, got %+v", echoSaved)
	}

	// 7. ClearAll on A must NOT wipe B's local items.
	if _, err := stA.SaveText("temp-a", store.SaveOptions{Deduplicate: true, MaxHistory: 50}); err != nil {
		t.Fatal(err)
	}
	if _, err := stB.SaveText("keep-b", store.SaveOptions{Deduplicate: true, MaxHistory: 50}); err != nil {
		t.Fatal(err)
	}
	a.clearAll()
	time.Sleep(100 * time.Millisecond)
	if itemsCheck, _ := stB.List("", "", 10); len(itemsCheck) != 1 || itemsCheck[0].Text != "keep-b" {
		t.Fatalf("expected ClearAll on A not to clear B, got %+v", itemsCheck)
	}
}

func TestLanSyncHeaderButtonStylesAcrossThemes(t *testing.T) {
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	a := newClipApp(st, nil)
	tt := ui.NewTester(a.view, panelWidth, panelHeight)
	tt.SetLocale("zh-Hans")

	for _, themeID := range []string{"default", "matcha", "cyberpunk", "terminal"} {
		a.settings.Theme = themeID
		a.settings.LanSyncEnabled = false
		a.lanSync.pendingSnap = nil
		a.lanSync.menuOpen = false
		tt.Frame()

		a.settings.LanSyncEnabled = true
		tt.Frame()

		a.lanSync.pendingSnap = &lansync.PendingSnapshot{OriginName: "Mac-A", ItemCount: 3}
		tt.Frame()

		a.lanSync.menuOpen = true
		tt.Frame()
		a.lanSync.menuOpen = false
		a.lanSync.pendingSnap = nil
		tt.Frame()
	}
}

func TestLanSyncGapCatchUpSnapshotFilterAndPasteNoEcho(t *testing.T) {
	dirA, dirB := t.TempDir(), t.TempDir()
	stA, err := store.OpenStore(dirA)
	if err != nil {
		t.Fatal(err)
	}
	defer stA.Close()
	stB, err := store.OpenStore(dirB)
	if err != nil {
		t.Fatal(err)
	}
	defer stB.Close()

	// Verify freshly generated LanSyncDeviceID is persisted across reloads.
	cfg1, err := stA.LoadSettings()
	if err != nil || cfg1.LanSyncDeviceID == "" {
		t.Fatalf("LoadSettings #1: cfg=%+v err=%v", cfg1, err)
	}
	cfg2, err := stA.LoadSettings()
	if err != nil || cfg2.LanSyncDeviceID != cfg1.LanSyncDeviceID {
		t.Fatalf("expected persistent LanSyncDeviceID %q, got %q (err=%v)", cfg1.LanSyncDeviceID, cfg2.LanSyncDeviceID, err)
	}

	a := newClipApp(stA, nil)
	b := newClipApp(stB, nil)
	a.settings.LanSyncImages = false
	b.settings.LanSyncImages = false
	startTestLanSync(t, a, "gap-a", "A")
	startTestLanSync(t, b, "gap-b", "B")

	code, _, err := b.lanSync.mgr.StartPairing(lansync.DefaultPairingTTL)
	if err != nil {
		t.Fatal(err)
	}
	peerB, err := a.lanSync.mgr.PairWithPeer(fmt.Sprintf("127.0.0.1:%d", b.lanSync.mgr.ListenPort()), code)
	if err != nil {
		t.Fatal(err)
	}
	a.upsertTrustedPeer(peerB)
	for _, p := range b.lanSync.mgr.TrustedPeers() {
		p.Addr = fmt.Sprintf("127.0.0.1:%d", a.lanSync.mgr.ListenPort())
		b.upsertTrustedPeer(p)
	}

	waitUntil := func(cond func() bool, msg string) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if cond() {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatal(msg)
	}

	// 1. Live push seq 1 -> B advances LastSeq to 1.
	it1, err := stA.SaveText("msg-1", store.SaveOptions{Deduplicate: true, MaxHistory: 50})
	if err != nil {
		t.Fatal(err)
	}
	a.pushItemToLanSync(it1.ID)
	waitUntil(func() bool {
		items, _ := stB.List("", "", 10)
		return len(items) == 1 && b.lanSync.mgr.PeerLastSeq("gap-a") == it1.ID
	}, "expected B to receive msg-1 and advance LastSeq")

	// 2. Simulate B offline during msg-2 and msg-3, then live push msg-4.
	// B must NOT jump LastSeq past 2 & 3; it must trigger catch-up and pull them.
	if _, err := stA.SaveText("msg-2", store.SaveOptions{Deduplicate: true, MaxHistory: 50}); err != nil {
		t.Fatal(err)
	}
	if _, err := stA.SaveText("msg-3", store.SaveOptions{Deduplicate: true, MaxHistory: 50}); err != nil {
		t.Fatal(err)
	}
	it4, err := stA.SaveText("msg-4", store.SaveOptions{Deduplicate: true, MaxHistory: 50})
	if err != nil {
		t.Fatal(err)
	}
	a.pushItemToLanSync(it4.ID)
	waitUntil(func() bool {
		items, _ := stB.List("", "", 10)
		return len(items) == 4 && b.lanSync.mgr.PeerLastSeq("gap-a") == it4.ID
	}, "expected B to catch up missed msg-2 & msg-3 when live push msg-4 arrives with seq gap")

	// 3. Pasting a remote-origin item on B must NOT echo it back to its origin peer A.
	itemsB, _ := stB.List("", "", 10)
	var remoteOnB store.ClipItem
	for _, it := range itemsB {
		if it.Text == "msg-1" {
			remoteOnB = it
			break
		}
	}
	if err := stA.Delete(it1.ID); err != nil {
		t.Fatal(err)
	}
	b.pushHistoryItemToLanSync(remoteOnB.ID)
	time.Sleep(100 * time.Millisecond)
	if itemsA, _ := stA.List("msg-1", "", 10); len(itemsA) != 0 {
		t.Fatalf("expected pasting remote item on B not to echo back to origin A, got %+v", itemsA)
	}

	// 4. Full snapshot export must exclude KindFile and respect LanSyncImages=false.
	if _, err := stA.SaveFiles([]string{"/local/only/file.txt"}, store.SaveOptions{Deduplicate: true, MaxHistory: 50}); err != nil {
		t.Fatal(err)
	}
	if _, err := stA.SaveImage([]byte{0x89, 0x50, 0x4e, 0x47, 1, 2, 3}, store.SaveOptions{Deduplicate: true, MaxHistory: 50}); err != nil {
		t.Fatal(err)
	}
	a.sendAllHistoryToPeers(a.settings.LanSyncTrustedPeers)
	waitUntil(func() bool { return b.lanSync.pendingSnap != nil }, "timed out waiting for filtered snapshot")
	if b.lanSync.pendingSnap.ItemCount != 3 || b.lanSync.pendingSnap.ImageCount != 0 {
		t.Fatalf("expected 3 text items and 0 images in snapshot, got items=%d images=%d", b.lanSync.pendingSnap.ItemCount, b.lanSync.pendingSnap.ImageCount)
	}
}

func TestLanSyncMenuInlinePeersAndThreeStateProbe(t *testing.T) {
	stA, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer stA.Close()
	stB, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer stB.Close()

	a := newClipApp(stA, nil)
	b := newClipApp(stB, nil)
	startTestLanSync(t, a, "probe-a", "Host-A")
	startTestLanSync(t, b, "probe-b", "LLX")

	// Pair A -> B (online peer).
	code, _, err := b.lanSync.mgr.StartPairing(lansync.DefaultPairingTTL)
	if err != nil {
		t.Fatal(err)
	}
	peerOnline, err := a.lanSync.mgr.PairWithPeer(fmt.Sprintf("127.0.0.1:%d", b.lanSync.mgr.ListenPort()), code)
	if err != nil {
		t.Fatal(err)
	}
	a.upsertTrustedPeer(peerOnline)

	// Allocate and immediately close a local port for a fast-fail offline peer.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	offlineAddr := ln.Addr().String()
	_ = ln.Close()
	peerOffline := lansync.TrustedPeer{
		DeviceID:   "probe-offline",
		DeviceName: "Offline-PC",
		Addr:       offlineAddr,
		KeyBase64:  peerOnline.KeyBase64,
	}
	a.upsertTrustedPeer(peerOffline)

	tt := ui.NewTester(a.view, panelWidth, panelHeight)
	tt.SetLocale("zh-Hans")
	tt.Frame()

	// Opening the header menu triggers concurrent lightweight probing.
	a.lanSync.menuOpen = true
	tt.Frame()
	tt.Frame()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		on := a.lanPeerProbeStatus(peerOnline.DeviceID)
		off := a.lanPeerProbeStatus(peerOffline.DeviceID)
		if on.Status == lansync.PeerOnline && off.Status == lansync.PeerOffline {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	on := a.lanPeerProbeStatus(peerOnline.DeviceID)
	off := a.lanPeerProbeStatus(peerOffline.DeviceID)
	if on.Status != lansync.PeerOnline || on.LatencyMs <= 0 {
		t.Fatalf("expected online peer probed with positive latency, got %+v", on)
	}
	if off.Status != lansync.PeerOffline {
		t.Fatalf("expected offline peer marked offline, got %+v", off)
	}

	// Render again with resolved three-state dots.
	tt.Frame()
	msgs := locales.In("zh-Hans")

	// Verify inline rendering (<= 3 peers): peer item is directly present in root menu
	// with no redundant section header or submenu trigger.
	if _, ok := tt.AccessByRole(ui.RoleMenuItem, "LLX"); !ok {
		t.Fatalf("expected inline peer item LLX directly visible in root menu, menu=%q", tt.Menu())
	}
	if _, ok := tt.AccessByRole(ui.RoleMenuItem, msgs.SettingsLanSyncTrustedTitle()); ok {
		t.Fatalf("did not expect redundant section header row in inline peer list")
	}
	if _, ok := tt.AccessByRole(ui.RoleMenuItem, msgs.LanMenuPeers(2)); ok {
		t.Fatalf("did not expect submenu trigger when peer count <= %d", lanMenuInlinePeerLimit)
	}

	// Closing menu preserves resolved online cache across close.
	a.lanSync.menuOpen = false
	tt.Frame()
	if st := a.lanPeerProbeStatus(peerOnline.DeviceID).Status; st != lansync.PeerOnline {
		t.Fatalf("expected resolved online cache preserved across close, got %v", st)
	}

	// Adding peers beyond inline limit switches cleanly to the submenu fallback,
	// and submenu keeps a comfortable minimum width for short device names like "LLX".
	a.upsertTrustedPeer(lansync.TrustedPeer{DeviceID: "probe-3", DeviceName: "Peer-3", Addr: offlineAddr, KeyBase64: peerOnline.KeyBase64})
	a.upsertTrustedPeer(lansync.TrustedPeer{DeviceID: "probe-4", DeviceName: "Peer-4", Addr: offlineAddr, KeyBase64: peerOnline.KeyBase64})
	a.lanSync.menuOpen = true
	tt.Frame()
	tt.Frame()
	subTrigger, ok := tt.AccessByRole(ui.RoleMenuItem, msgs.LanMenuPeers(4))
	if !ok {
		t.Fatalf("expected submenu trigger %q when peer count > %d, menu=%q", msgs.LanMenuPeers(4), lanMenuInlinePeerLimit, tt.Menu())
	}
	tt.Move(subTrigger.Bounds.X+subTrigger.Bounds.W/2, subTrigger.Bounds.Y+subTrigger.Bounds.H/2)
	tt.Frame()
	subItem, ok := tt.AccessByRole(ui.RoleMenuItem, "LLX")
	if !ok {
		t.Fatalf("expected submenu peer item LLX visible after hovering overflow trigger")
	}
	if subItem.Bounds.W < lanSubMenuMinWidth-16 {
		t.Fatalf("expected submenu item width >= %.0f, got %.1f", lanSubMenuMinWidth-16, subItem.Bounds.W)
	}

	// Turning LAN sync off stops manager, clears cached probe states,
	// and hides paired peer entries from the header menu (leaving only toggle + settings).
	a.lanSync.menuOpen = false
	tt.Frame()
	a.settings.LanSyncEnabled = false
	a.syncLanSyncConfig()
	if st := a.lanSync.mgr.PeerProbeStatus(peerOnline.DeviceID).Status; st != lansync.PeerUnknown {
		t.Fatalf("expected probe cache cleared when LAN sync disabled, got %v", st)
	}
	a.lanSync.menuOpen = true
	tt.Frame()
	tt.Frame()
	wantDisabledMenu := []string{msgs.LanMenuToggle(), "-", msgs.LanMenuSettings()}
	if got := tt.Menu(); !slices.Equal(got, wantDisabledMenu) {
		t.Fatalf("expected disabled menu with 4 peers to be %q, got %q", wantDisabledMenu, got)
	}
	a.settings.LanSyncTrustedPeers = a.settings.LanSyncTrustedPeers[:1]
	tt.Frame()
	if got := tt.Menu(); !slices.Equal(got, wantDisabledMenu) {
		t.Fatalf("expected disabled menu with 1 peer to be %q, got %q", wantDisabledMenu, got)
	}
	a.settings.LanSyncTrustedPeers = nil
	tt.Frame()
	if got := tt.Menu(); !slices.Equal(got, wantDisabledMenu) {
		t.Fatalf("expected disabled menu with 0 peers to be %q, got %q", wantDisabledMenu, got)
	}
}

func TestLanSyncSettingsUXImprovements(t *testing.T) {
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	a := newClipApp(st, nil)
	startTestLanSync(t, a, "cfg-a", "Host-A")
	port := a.lanSync.mgr.ListenPort()
	a.settings.LanSyncPort = port
	a.lanSync.localIPs = []string{"192.168.10.185"}
	a.lanSync.localIPsAt = time.Now()
	a.upsertTrustedPeer(lansync.TrustedPeer{
		DeviceID:   "peer-1",
		DeviceName: "Mac-Mini",
		Addr:       "192.168.10.20:19847",
		KeyBase64:  "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
	})

	var copied []string
	prevCopyFn := writeLanClipboardTextFn
	writeLanClipboardTextFn = func(s string) { copied = append(copied, s) }
	defer func() { writeLanClipboardTextFn = prevCopyFn }()

	a.settingsPage.open = true
	a.expanded.lanSync = true
	tt := ui.NewTester(a.view, panelWidth, 1400)
	tt.SetLocale("zh-Hans")
	tt.Frame()
	tt.Frame()

	msgs := locales.In("zh-Hans")
	wantAddr := fmt.Sprintf("192.168.10.185:%d", port)

	// 1 & 5. Local LAN address pill matches port input height and copies on click.
	addrInfo, ok := tt.AccessByRole(ui.RoleButton, wantAddr)
	if !ok {
		t.Fatalf("expected clickable local LAN address button %q", wantAddr)
	}
	portInfo, ok := tt.AccessByRole(ui.RoleTextField, msgs.SettingsLanSyncListen())
	if !ok {
		t.Fatalf("expected listen port input %q", msgs.SettingsLanSyncListen())
	}
	if addrInfo.Bounds.H != portInfo.Bounds.H {
		t.Fatalf("expected local address height (%.1f) == port input height (%.1f)", addrInfo.Bounds.H, portInfo.Bounds.H)
	}
	tt.ClickAt(addrInfo.Bounds.X+addrInfo.Bounds.W/2, addrInfo.Bounds.Y+addrInfo.Bounds.H/2)
	tt.Frame()
	if len(copied) == 0 || copied[len(copied)-1] != wantAddr {
		t.Fatalf("expected clicking local address to copy %q, got %v", wantAddr, copied)
	}

	// 2. Port input has no Apply button and applies automatically when focus leaves.
	if _, ok := tt.AccessByRole(ui.RoleButton, "应用"); ok {
		t.Fatalf("expected port Apply button to be removed")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	newPort := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	tt.ClickAt(portInfo.Bounds.X+portInfo.Bounds.W/2, portInfo.Bounds.Y+portInfo.Bounds.H/2)
	tt.Frame()
	a.lanSync.portBuf = fmt.Sprintf("%d", newPort)
	tt.Frame()
	// Click blank title area to blur the port input and trigger auto-apply.
	tt.ClickAt(180, 24)
	tt.Frame()
	tt.Frame()
	if a.settings.LanSyncPort != newPort {
		t.Fatalf("expected listen port auto-applied to %d on blur, got %d", newPort, a.settings.LanSyncPort)
	}

	// 4. Generating a pairing code copies it immediately, shows inline pill without shifting layout,
	// clicking pill re-copies, and close button stops pairing.
	pairAddrBefore, ok := tt.AccessByRole(ui.RoleTextField, msgs.SettingsLanSyncPairAddrPlaceholder())
	if !ok {
		t.Fatalf("expected pair address input before generating code")
	}
	genBtn, ok := tt.AccessByRole(ui.RoleButton, msgs.SettingsLanSyncGenCodeBtn())
	if !ok {
		t.Fatalf("expected generate pairing code button")
	}
	copied = copied[:0]
	tt.ClickAt(genBtn.Bounds.X+genBtn.Bounds.W/2, genBtn.Bounds.Y+genBtn.Bounds.H/2)
	tt.Frame()
	code, _, active := a.lanSync.mgr.PairingStatus()
	if !active || len(code) != 6 {
		t.Fatalf("expected active 6-digit pairing code, got active=%v code=%q", active, code)
	}
	if len(copied) == 0 || copied[len(copied)-1] != code {
		t.Fatalf("expected generated pairing code %q copied to clipboard, got %v", code, copied)
	}

	// Verify segmented address | code pair box sits on a single compact row aligned with the Pair button
	// and did NOT shift vertically when pairing code became active.
	pairAddrInfo, ok := tt.AccessByRole(ui.RoleTextField, msgs.SettingsLanSyncPairAddrPlaceholder())
	if !ok {
		t.Fatalf("expected pair address input")
	}
	if pairAddrInfo.Bounds.Y != pairAddrBefore.Bounds.Y {
		t.Fatalf("expected zero layout shift on pairing code activation: before=%.1f after=%.1f", pairAddrBefore.Bounds.Y, pairAddrInfo.Bounds.Y)
	}
	pairCodeInfo, ok := tt.AccessByRole(ui.RoleTextField, msgs.SettingsLanSyncPairCodePlaceholder())
	if !ok {
		t.Fatalf("expected pair code input")
	}
	pairBtnInfo, ok := tt.AccessByRole(ui.RoleButton, msgs.SettingsLanSyncPairBtn())
	if !ok {
		t.Fatalf("expected pair button")
	}
	if pairAddrInfo.Bounds.Y != pairCodeInfo.Bounds.Y || pairBtnInfo.Bounds.H != portInfo.Bounds.H {
		t.Fatalf("expected segmented addr/code inputs on one row and aligned height: addr=%+v code=%+v btn=%+v port=%+v",
			pairAddrInfo.Bounds, pairCodeInfo.Bounds, pairBtnInfo.Bounds, portInfo.Bounds)
	}
	codePill, ok := tt.AccessByRole(ui.RoleButton, code)
	if !ok {
		t.Fatalf("expected inline clickable pairing code pill %q", code)
	}
	copied = copied[:0]
	tt.ClickAt(codePill.Bounds.X+codePill.Bounds.W/2, codePill.Bounds.Y+codePill.Bounds.H/2)
	tt.Frame()
	if len(copied) != 1 || copied[0] != code {
		t.Fatalf("expected clicking inline pairing code pill to re-copy %q, got %v", code, copied)
	}
	stopBtn, ok := tt.AccessByRole(ui.RoleButton, msgs.SettingsLanSyncStopCodeBtn())
	if !ok {
		t.Fatalf("expected close pairing icon button")
	}
	tt.ClickAt(stopBtn.Bounds.X+stopBtn.Bounds.W/2, stopBtn.Bounds.Y+stopBtn.Bounds.H/2)
	tt.Frame()
	if _, _, stillActive := a.lanSync.mgr.PairingStatus(); stillActive {
		t.Fatalf("expected pairing stopped after clicking close button")
	}

	// 3. Removing a paired device requires a second click and resets when clicking outside.
	rmBtn, ok := tt.AccessByRole(ui.RoleButton, msgs.SettingsLanSyncRemoveBtn())
	if !ok {
		t.Fatalf("expected Remove button for paired peer")
	}
	tt.ClickAt(rmBtn.Bounds.X+rmBtn.Bounds.W/2, rmBtn.Bounds.Y+rmBtn.Bounds.H/2)
	tt.Frame()
	if len(a.settings.LanSyncTrustedPeers) != 1 || a.lanSync.confirmRemovePeerID != "peer-1" {
		t.Fatalf("expected first click to arm remove confirm without deleting, peers=%d armed=%q", len(a.settings.LanSyncTrustedPeers), a.lanSync.confirmRemovePeerID)
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, msgs.SettingsLanSyncConfirmRemoveBtn()); !ok {
		t.Fatalf("expected Confirm Remove button visible after first click")
	}
	// Clicking blank area immediately resets the armed state without leaving Settings.
	tt.ClickAt(180, 24)
	tt.Frame()
	if a.lanSync.confirmRemovePeerID != "" {
		t.Fatalf("expected clicking outside to reset remove confirm, still %q", a.lanSync.confirmRemovePeerID)
	}
	// Clicking Remove twice deletes the peer.
	rmBtn, _ = tt.AccessByRole(ui.RoleButton, msgs.SettingsLanSyncRemoveBtn())
	tt.ClickAt(rmBtn.Bounds.X+rmBtn.Bounds.W/2, rmBtn.Bounds.Y+rmBtn.Bounds.H/2)
	tt.Frame()
	confirmBtn, ok := tt.AccessByRole(ui.RoleButton, msgs.SettingsLanSyncConfirmRemoveBtn())
	if !ok {
		t.Fatalf("expected Confirm Remove button on re-arm")
	}
	tt.ClickAt(confirmBtn.Bounds.X+confirmBtn.Bounds.W/2, confirmBtn.Bounds.Y+confirmBtn.Bounds.H/2)
	tt.Frame()
	if len(a.settings.LanSyncTrustedPeers) != 0 || a.lanSync.confirmRemovePeerID != "" {
		t.Fatalf("expected peer removed after second click, peers=%d armed=%q", len(a.settings.LanSyncTrustedPeers), a.lanSync.confirmRemovePeerID)
	}
}

func TestLanSyncDeviceNameAndPeerAlias(t *testing.T) {
	stA, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer stA.Close()

	stB, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer stB.Close()

	a := newClipApp(stA, nil)
	b := newClipApp(stB, nil)
	startTestLanSync(t, a, "alias-a", "RawHost-A")
	startTestLanSync(t, b, "alias-b", "DESKTOP-RAW99")
	a.settings.LanSyncPort = a.lanSync.mgr.ListenPort()
	b.settings.LanSyncPort = b.lanSync.mgr.ListenPort()

	// Pair A <-> B so B can ping A to verify live DeviceName updates.
	code, _, err := b.lanSync.mgr.StartPairing(time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	peerB, err := a.lanSync.mgr.PairWithPeer(fmt.Sprintf("127.0.0.1:%d", b.lanSync.mgr.ListenPort()), code)
	if err != nil {
		t.Fatal(err)
	}
	a.upsertTrustedPeer(peerB)
	for _, p := range b.lanSync.mgr.TrustedPeers() {
		b.upsertTrustedPeer(p)
	}
	if len(b.settings.LanSyncTrustedPeers) != 1 {
		t.Fatalf("expected B to have A paired, got %d", len(b.settings.LanSyncTrustedPeers))
	}

	// Save a historical clipboard item from B before any alias is configured.
	if _, err := stA.SaveText("from-desktop", store.SaveOptions{
		Deduplicate:      true,
		MaxHistory:       50,
		OriginDeviceID:   peerB.DeviceID,
		OriginDeviceName: peerB.DeviceName,
	}); err != nil {
		t.Fatal(err)
	}
	a.reload()

	a.settingsPage.open = true
	a.expanded.lanSync = true
	tt := ui.NewTester(a.view, panelWidth, 1400)
	tt.Frame()
	msgs := locales.In("zh-Hans")

	// 1. Local display name input matches port input height and applies on blur.
	nameInfo, ok := tt.AccessByRole(ui.RoleTextField, msgs.SettingsLanSyncDeviceName())
	if !ok {
		t.Fatalf("expected local device name input")
	}
	portInfo, ok := tt.AccessByRole(ui.RoleTextField, msgs.SettingsLanSyncListen())
	if !ok {
		t.Fatalf("expected port input")
	}
	if nameInfo.Bounds.H != portInfo.Bounds.H {
		t.Fatalf("expected device name height %.1f == port height %.1f", nameInfo.Bounds.H, portInfo.Bounds.H)
	}
	tt.ClickAt(nameInfo.Bounds.X+nameInfo.Bounds.W/2, nameInfo.Bounds.Y+nameInfo.Bounds.H/2)
	tt.Frame()
	a.lanSync.deviceNameBuf = "  工作室 Win  "
	tt.Frame()
	// Click blank title area to blur and auto-apply.
	tt.ClickAt(180, 24)
	tt.Frame()
	if a.settings.LanSyncDeviceName != "工作室 Win" {
		t.Fatalf("expected LanSyncDeviceName applied on blur, got %q", a.settings.LanSyncDeviceName)
	}
	// Verify peer B sees the updated DeviceName over live /sync/ping.
	pingRes, err := b.lanSync.mgr.PingPeer(lansync.ToTrustedPeer(b.settings.LanSyncTrustedPeers[0]))
	if err != nil {
		t.Fatalf("ping A after rename: %v", err)
	}
	if pingRes.DeviceName != "工作室 Win" {
		t.Fatalf("expected live ping DeviceName=%q, got %q", "工作室 Win", pingRes.DeviceName)
	}

	// 2. Paired peer inline alias edit: Escape cancels without closing settings, blur commits.
	aliasBtnLabel := msgs.SettingsLanSyncAliasLabel() + " " + peerB.DeviceName
	aliasBtn, ok := tt.AccessByRole(ui.RoleButton, aliasBtnLabel)
	if !ok {
		t.Fatalf("expected peer alias button %q", aliasBtnLabel)
	}
	tt.ClickAt(aliasBtn.Bounds.X+aliasBtn.Bounds.W/2, aliasBtn.Bounds.Y+aliasBtn.Bounds.H/2)
	tt.Frame()
	if a.lanSync.editAliasPeerID != peerB.DeviceID {
		t.Fatalf("expected inline alias edit started for %q, got %q", peerB.DeviceID, a.lanSync.editAliasPeerID)
	}
	aliasInput, ok := tt.AccessByRole(ui.RoleTextField, msgs.SettingsLanSyncAliasLabel())
	if !ok {
		t.Fatalf("expected inline alias text field")
	}
	if aliasInput.Bounds.H != aliasBtn.Bounds.H {
		t.Fatalf("expected inline alias input height %.1f == button height %.1f", aliasInput.Bounds.H, aliasBtn.Bounds.H)
	}
	a.lanSync.editAliasBuf = "临时取消"
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !a.settingsPage.open || a.lanSync.editAliasPeerID != "" || a.settings.LanSyncTrustedPeers[0].Alias != "" {
		t.Fatalf("expected Escape to cancel alias edit and stay in settings, open=%v editing=%q alias=%q",
			a.settingsPage.open, a.lanSync.editAliasPeerID, a.settings.LanSyncTrustedPeers[0].Alias)
	}

	// Open again, set alias, and commit on blur.
	aliasBtn, _ = tt.AccessByRole(ui.RoleButton, aliasBtnLabel)
	tt.ClickAt(aliasBtn.Bounds.X+aliasBtn.Bounds.W/2, aliasBtn.Bounds.Y+aliasBtn.Bounds.H/2)
	tt.Frame()
	a.lanSync.editAliasBuf = "  书房 Mac  "
	tt.Frame()
	tt.ClickAt(180, 24)
	tt.Frame()
	if got := a.settings.LanSyncTrustedPeers[0].Alias; got != "书房 Mac" {
		t.Fatalf("expected peer alias committed on blur, got %q", got)
	}

	// 3. Persistence round-trip (no DB schema migration needed) & remote sync preserves alias.
	reloaded, err := stA.LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.LanSyncDeviceName != "工作室 Win" || len(reloaded.LanSyncTrustedPeers) != 1 || reloaded.LanSyncTrustedPeers[0].Alias != "书房 Mac" {
		t.Fatalf("expected persisted device name and peer alias, got %+v", reloaded)
	}
	a.syncPeerFromManager(lansync.TrustedPeer{DeviceID: peerB.DeviceID, DeviceName: "DESKTOP-NEWNAME", LastSeen: time.Now().UnixMilli()})
	a.upsertTrustedPeer(lansync.TrustedPeer{
		DeviceID:   peerB.DeviceID,
		DeviceName: "DESKTOP-NEWNAME",
		Addr:       peerB.Addr,
		KeyBase64:  peerB.KeyBase64,
	})
	if p := a.settings.LanSyncTrustedPeers[0]; p.Alias != "书房 Mac" || p.DeviceName != "DESKTOP-NEWNAME" {
		t.Fatalf("expected alias preserved while DeviceName refreshed, got %+v", p)
	}
	if sub := lanPeerTooltip(a.settings.LanSyncTrustedPeers[0], msgs); strings.Contains(sub, "DESKTOP-NEWNAME") {
		t.Fatalf("expected card subtitle not to include original device name, got %q", sub)
	}

	// 4. Header sync menu and historical clipboard item dynamically display the alias.
	a.closeSettings()
	a.lanSync.menuOpen = true
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleMenuItem, "书房 Mac"); !ok {
		t.Fatalf("expected header sync menu to display peer alias %q", "书房 Mac")
	}
	if got := a.lanOriginDisplayName(peerB.DeviceID, "DESKTOP-RAW99"); got != "书房 Mac" {
		t.Fatalf("expected historical origin display name to resolve to alias, got %q", got)
	}

	// 5. Clearing alias restores original DeviceName.
	a.setTrustedPeerAlias(peerB.DeviceID, "   ")
	if got := lansync.PeerDisplayName(a.settings.LanSyncTrustedPeers[0]); got != "DESKTOP-NEWNAME" {
		t.Fatalf("expected clearing alias to fall back to DeviceName, got %q", got)
	}
}

func TestLanSyncSettingsEditsFlushOnCollapseHideAndEmptyAddrTooltip(t *testing.T) {
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	a := newClipApp(st, nil)
	a.settings.LanSyncTrustedPeers = []store.LanTrustedPeer{{
		DeviceID:   "dev-x",
		DeviceName: "Mac-X",
		Addr:       "192.168.1.50:19847",
		KeyBase64:  "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
	}}
	a.settingsPage.open = true
	a.expanded.lanSync = true

	tt := ui.NewTester(a.view, panelWidth, panelHeight)
	tt.SetLocale("zh-Hans")
	tt.Frame()

	// Collapsing the LAN settings group commits pending alias/name edits and clears remove confirmation.
	a.lanSync.deviceNameBuf = "折叠提交名"
	a.beginPeerAliasEdit(a.settings.LanSyncTrustedPeers[0])
	a.lanSync.editAliasBuf = "折叠别名"
	a.armOrRemoveTrustedPeer("dev-x")
	a.expanded.lanSync = false
	tt.Frame()

	if a.settings.LanSyncDeviceName != "折叠提交名" {
		t.Fatalf("expected device name flushed on collapse, got %q", a.settings.LanSyncDeviceName)
	}
	if a.settings.LanSyncTrustedPeers[0].Alias != "折叠别名" || a.lanSync.editAliasPeerID != "" {
		t.Fatalf("expected alias flushed on collapse, alias=%q editing=%q", a.settings.LanSyncTrustedPeers[0].Alias, a.lanSync.editAliasPeerID)
	}
	if a.lanSync.confirmRemovePeerID != "" {
		t.Fatalf("expected confirmRemovePeerID cleared on collapse, got %q", a.lanSync.confirmRemovePeerID)
	}

	// Hiding the panel window also flushes in-progress LAN settings edits and clears confirmation state.
	a.expanded.lanSync = true
	tt.Frame()
	a.lanSync.deviceNameBuf = "隐藏提交名"
	a.beginPeerAliasEdit(a.settings.LanSyncTrustedPeers[0])
	a.lanSync.editAliasBuf = "隐藏别名"
	a.armOrRemoveTrustedPeer("dev-x")
	a.hidePanelWindow()

	if a.settings.LanSyncDeviceName != "隐藏提交名" || a.settings.LanSyncTrustedPeers[0].Alias != "隐藏别名" || a.lanSync.confirmRemovePeerID != "" {
		t.Fatalf("expected hidePanelWindow to flush LAN edits, name=%q alias=%q confirm=%q",
			a.settings.LanSyncDeviceName, a.settings.LanSyncTrustedPeers[0].Alias, a.lanSync.confirmRemovePeerID)
	}

	// Tooltip without Addr must not include a leading separator.
	msgs := locales.In("zh-Hans")
	tip := lanPeerTooltip(store.LanTrustedPeer{LastSeen: time.Now().UnixMilli()}, msgs)
	if strings.HasPrefix(tip, " · ") || tip == "" {
		t.Fatalf("unexpected empty-addr tooltip: %q", tip)
	}
}
