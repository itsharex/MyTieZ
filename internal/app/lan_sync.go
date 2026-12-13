package app

import (
	"errors"
	"log"
	"slices"
	"strconv"
	"time"

	"mytiez/internal/lansync"
	"mytiez/internal/store"
	"mytiez/locales"

	"github.com/egoist/mygo"
)

type lanSyncState struct {
	mgr           *lansync.Manager
	menuOpen      bool
	sendingSnap   bool
	applyingSnap  bool
	pendingSnap   *lansync.PendingSnapshot
	portBuf       string
	portLoaded    bool
	pairAddrBuf   string
	pairCodeBuf   string
	pairingBusy   bool
	testingPeerID string
	lastAutoScan  time.Time
	localIPs      []string
	localIPsAt    time.Time
}

func (a *clipApp) runOnUI(fn func()) {
	if a.panel != nil {
		a.panel.Update(fn)
	} else {
		fn()
	}
}

func (a *clipApp) lanSyncRuntimeOpts() lansync.RuntimeOptions {
	return lansync.RuntimeOptions{
		Deduplicate: a.settings.Deduplicate,
		MaxHistory:  a.settings.MaxHistory,
		SyncImages:  a.settings.LanSyncImages,
		SelfID:      a.settings.LanSyncDeviceID,
		UpdateText:  a.updateTextOptions(),
	}
}

func (a *clipApp) refreshLanSyncRuntimeOpts() {
	if a.lanSync.mgr != nil {
		a.lanSync.mgr.SetRuntimeOptions(a.lanSyncRuntimeOpts())
	}
}

func (a *clipApp) lanSyncConfig() lansync.Config {
	port := a.settings.LanSyncPort
	if port <= 0 || port > 65535 {
		port = lansync.DefaultPort
	}
	peers := make([]lansync.TrustedPeer, len(a.settings.LanSyncTrustedPeers))
	for i, p := range a.settings.LanSyncTrustedPeers {
		peers[i] = lansync.TrustedPeer(p)
	}
	return lansync.Config{Port: port, DeviceID: a.settings.LanSyncDeviceID, TrustedPeers: peers}
}

func (a *clipApp) lanSyncCallbacks() lansync.ManagerCallbacks {
	return lansync.ManagerCallbacks{
		OnItemSaved: func(item store.ClipItem, writeClipboard bool) {
			a.runOnUI(func() {
				if writeClipboard && a.settings.LanSyncWriteClip && !a.clipWatch.paused {
					a.clipWatch.markSelfCopyHash(item.Hash)
					if mygo.App.IsReady() || writeClipItemFn != nil {
						if err := writeClipItemFn(item, false); err != nil {
							log.Printf("lan sync write clipboard: %v", err)
						} else {
							a.clipWatch.captureIgnoreSeq()
						}
					}
				}
				if a.panel == nil || a.panel.IsVisible() {
					a.reload()
				}
			})
		},
		OnItemMutated: func(ev lansync.ItemEvent, id int64) {
			a.runOnUI(func() {
				switch ev.Action {
				case "pin":
					a.syncQuickPasteHotkeys()
				case "tags":
					a.widePreview.invalidateHydrated(id)
				case "edit":
					a.richCache.invalidate(id)
					a.widePreview.invalidateHydrated(id)
				case "delete":
					a.removeTempFilesForID(id)
					a.removeIDFromQueueAndSelection(id)
					a.syncQuickPasteHotkeys()
				}
				if a.panel == nil || a.panel.IsVisible() {
					a.reload()
				}
			})
		},
		OnPaired: func(peer lansync.TrustedPeer) {
			a.runOnUI(func() {
				a.upsertTrustedPeer(peer)
				a.setStatus(locales.SettingsLanSyncPairOK(peer.DeviceName))
			})
		},
		OnPeerUpdated: func(peer lansync.TrustedPeer) {
			a.runOnUI(func() { a.syncPeerFromManager(peer) })
		},
		OnDiscovered: func(lansync.DiscoveredPeer) {
			a.runOnUI(func() {
				if a.panel != nil && a.panel.IsVisible() && a.settingsPage.open {
					a.panel.Invalidate()
				}
			})
		},
		OnSnapshotReady: func(snap lansync.PendingSnapshot) {
			a.runOnUI(func() {
				lansync.DismissSnapshot(a.lanSync.pendingSnap)
				s := snap
				a.lanSync.pendingSnap = &s
				a.setStatus(locales.LanSnapReceivedToast(snap.OriginName, snap.ItemCount))
				if a.panel != nil && a.panel.IsVisible() {
					a.panel.Invalidate()
				}
			})
		},
	}
}

func (a *clipApp) ensureLanSyncMgr() *lansync.Manager {
	if a.lanSync.mgr == nil {
		a.lanSync.mgr = lansync.NewManager(a.store, a.lanSyncConfig(), a.lanSyncRuntimeOpts(), a.lanSyncCallbacks())
	}
	return a.lanSync.mgr
}

func (a *clipApp) initLanSync() { a.syncLanSyncConfig() }

func (a *clipApp) syncLanSyncConfig() {
	if a.lanSync.mgr == nil {
		a.lanSync.mgr = lansync.NewManager(a.store, a.lanSyncConfig(), a.lanSyncRuntimeOpts(), a.lanSyncCallbacks())
	} else {
		a.lanSync.mgr.SetRuntimeOptions(a.lanSyncRuntimeOpts())
		if err := a.lanSync.mgr.UpdateConfig(a.lanSyncConfig()); err != nil {
			log.Printf("lan sync update config: %v", err)
			a.setStatus(locales.SettingsLanSyncStartErr(err.Error()))
			return
		}
	}
	if !a.settings.LanSyncEnabled {
		a.lanSync.mgr.Stop()
		return
	}
	if err := a.lanSync.mgr.Start(); err != nil {
		log.Printf("lan sync start: %v", err)
		a.settings.LanSyncEnabled = false
		a.persistSettings()
		a.setStatus(locales.SettingsLanSyncStartErr(err.Error()))
	}
}

func (a *clipApp) stopLanSync() {
	if a.lanSync.mgr != nil {
		a.lanSync.mgr.Stop()
	}
	a.dismissPendingLanSnapshot()
}

func (a *clipApp) upsertTrustedPeer(peer lansync.TrustedPeer) {
	sp := store.LanTrustedPeer(peer)
	if idx := slices.IndexFunc(a.settings.LanSyncTrustedPeers, func(p store.LanTrustedPeer) bool { return p.DeviceID == sp.DeviceID }); idx >= 0 {
		if sp.LastSeq == 0 {
			sp.LastSeq = a.settings.LanSyncTrustedPeers[idx].LastSeq
		}
		a.settings.LanSyncTrustedPeers[idx] = sp
	} else {
		a.settings.LanSyncTrustedPeers = append(a.settings.LanSyncTrustedPeers, sp)
	}
	if a.lanSync.mgr != nil {
		a.lanSync.mgr.UpsertTrustedPeer(peer)
	}
	a.persistSettings()
}

func (a *clipApp) removeTrustedPeer(deviceID string) {
	a.settings.LanSyncTrustedPeers = slices.DeleteFunc(a.settings.LanSyncTrustedPeers, func(p store.LanTrustedPeer) bool { return p.DeviceID == deviceID })
	if a.lanSync.mgr != nil {
		a.lanSync.mgr.RemoveTrustedPeer(deviceID)
	}
	a.persistSettings()
}

func (a *clipApp) syncPeerFromManager(peer lansync.TrustedPeer) {
	idx := slices.IndexFunc(a.settings.LanSyncTrustedPeers, func(p store.LanTrustedPeer) bool { return p.DeviceID == peer.DeviceID })
	if idx < 0 {
		return
	}
	p, orig := a.settings.LanSyncTrustedPeers[idx], a.settings.LanSyncTrustedPeers[idx]
	if peer.Addr != "" {
		p.Addr = peer.Addr
	}
	if peer.DeviceName != "" {
		p.DeviceName = peer.DeviceName
	}
	p.LastSeen, p.LastSeq = max(p.LastSeen, peer.LastSeen), max(p.LastSeq, peer.LastSeq)
	if p == orig {
		return
	}
	a.settings.LanSyncTrustedPeers[idx] = p
	a.schedulePersistSettings()
}

func (a *clipApp) pushItemToLanSync(id int64)        { a.pushLanSyncItem(id, false) }
func (a *clipApp) pushHistoryItemToLanSync(id int64) { a.pushLanSyncItem(id, true) }

func (a *clipApp) pushLanSyncItem(id int64, fromHistory bool) {
	if !a.settings.LanSyncEnabled || a.clipWatch.paused || a.lanSync.mgr == nil {
		return
	}
	if err := a.lanSync.mgr.PushItem(id, fromHistory); errors.Is(err, lansync.ErrPayloadTooLarge) {
		a.setStatus(locales.SettingsLanSyncOversize())
	}
}

func (a *clipApp) lanSyncSnapshotForEvent(id int64) (store.ClipItem, bool) {
	if !a.settings.LanSyncEnabled || a.clipWatch.paused || a.lanSync.mgr == nil {
		return store.ClipItem{}, false
	}
	return a.lanSync.mgr.SnapshotForEvent(id)
}

func (a *clipApp) pushLanSyncItemEvent(item store.ClipItem, action string, pinned bool, tags []string, newText string) {
	if !a.settings.LanSyncEnabled || a.clipWatch.paused || a.lanSync.mgr == nil {
		return
	}
	a.lanSync.mgr.PushItemEvent(item, action, pinned, tags, newText)
}

func (a *clipApp) refreshLanSyncDiscovery() {
	if a.lanSync.mgr != nil {
		a.lanSync.mgr.RefreshDiscovery()
	}
}

func (a *clipApp) dismissPendingLanSnapshot() {
	lansync.DismissSnapshot(a.lanSync.pendingSnap)
	a.lanSync.pendingSnap = nil
	a.confirm.lanOverwrite = false
}

func (a *clipApp) sendAllHistoryToPeers(targets []store.LanTrustedPeer) {
	if a.lanSync.sendingSnap || a.lanSync.mgr == nil || !a.lanSync.mgr.Running() || len(targets) == 0 {
		return
	}
	peers := make([]lansync.TrustedPeer, len(targets))
	for i, p := range targets {
		peers[i] = lansync.TrustedPeer(p)
	}
	targetName := locales.LanMenuSendToAll()
	if len(targets) == 1 {
		targetName = lanPeerDisplayName(targets[0])
	}
	mgr := a.lanSync.mgr
	a.lanSync.sendingSnap = true
	go func() {
		rep := mgr.SendAllHistory(peers)
		a.runOnUI(func() {
			a.lanSync.sendingSnap = false
			if rep.FirstErr != nil {
				if rep.SentCount == 0 {
					a.setStatus(locales.LanSnapSendErr(rep.FirstErr.Error()))
				} else {
					a.setStatus(locales.LanSnapSendPartial(rep.SentCount, rep.TotalCount, rep.FirstErr.Error()))
				}
				return
			}
			a.setStatus(locales.LanSnapSendDone(targetName, rep.ItemCount))
		})
	}()
}

func (a *clipApp) applyPendingLanSnapshot(replace bool) {
	snap := a.lanSync.pendingSnap
	if snap == nil || a.lanSync.applyingSnap || a.lanSync.mgr == nil {
		return
	}
	a.lanSync.pendingSnap = nil
	a.confirm.lanOverwrite = false
	a.lanSync.applyingSnap = true
	mgr, pending := a.lanSync.mgr, *snap
	go func() {
		res, err := mgr.ApplySnapshot(pending, replace)
		a.runOnUI(func() {
			a.lanSync.applyingSnap = false
			if err != nil {
				a.setStatus(locales.LanSnapApplyErr(err.Error()))
				return
			}
			a.reload()
			a.syncQuickPasteHotkeys()
			if replace {
				a.setStatus(locales.LanSnapReplaceDone(res.Imported))
			} else {
				a.setStatus(locales.SettingsImportDone(strconv.Itoa(res.Imported), strconv.Itoa(res.Skipped)))
			}
		})
	}()
}
