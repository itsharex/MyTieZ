package lansync

import (
	"fmt"
	"testing"
	"time"

	"mytiez/internal/store"
)

func TestManagerHeadlessSyncAndSnapshot(t *testing.T) {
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

	readySnap := make(chan PendingSnapshot, 1)
	mgrA := NewManager(stA, Config{Port: 0, DiscoveryPort: -1, DeviceID: "m-a", DeviceName: "MgrA"}, RuntimeOptions{
		Deduplicate: true, MaxHistory: 50, SyncImages: true, SelfID: "m-a",
	}, ManagerCallbacks{})
	mgrB := NewManager(stB, Config{Port: 0, DiscoveryPort: -1, DeviceID: "m-b", DeviceName: "MgrB"}, RuntimeOptions{
		Deduplicate: true, MaxHistory: 50, SyncImages: true, SelfID: "m-b",
	}, ManagerCallbacks{
		OnSnapshotReady: func(snap PendingSnapshot) { readySnap <- snap },
	})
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
	peerB, err := mgrA.PairWithPeer(fmt.Sprintf("127.0.0.1:%d", mgrB.ListenPort()), code)
	if err != nil {
		t.Fatal(err)
	}

	it, err := stA.SaveText("headless-sync", store.SaveOptions{Deduplicate: true, MaxHistory: 50})
	if err != nil {
		t.Fatal(err)
	}
	if err := mgrA.PushItem(it.ID, false); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		items, _ := stB.List("", "", 10)
		if len(items) == 1 && items[0].Text == "headless-sync" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if items, _ := stB.List("", "", 10); len(items) != 1 || items[0].OriginDeviceID != "m-a" {
		t.Fatalf("expected headless sync to persist item on B, got %+v", items)
	}

	// Send full snapshot and apply without any UI layer.
	if _, err := stA.SaveText("snap-extra", store.SaveOptions{Deduplicate: true, MaxHistory: 50}); err != nil {
		t.Fatal(err)
	}
	rep := mgrA.SendAllHistory([]TrustedPeer{peerB})
	if rep.FirstErr != nil || rep.SentCount != 1 || rep.ItemCount != 2 {
		t.Fatalf("unexpected snapshot send report: %+v", rep)
	}
	select {
	case snap := <-readySnap:
		res, err := mgrB.ApplySnapshot(snap, false)
		if err != nil || res.Imported != 1 || res.Skipped != 1 {
			t.Fatalf("ApplySnapshot = (%+v, %v), want imported=1 skipped=1", res, err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for PendingSnapshot")
	}
}
