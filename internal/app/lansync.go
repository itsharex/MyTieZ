package app

import (
	"errors"
	"log"
	"strconv"
	"time"

	"mytiez/internal/lansync"
	"mytiez/internal/store"
	"mytiez/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const lanPeerRemoveConfirmTTL = 3 * time.Second

var writeLanClipboardTextFn func(string)

type lanSyncState struct {
	mgr                   *lansync.Manager
	menuOpen              bool
	menuWasOpen           bool
	menuRoot              ui.Handle
	sendingSnap           bool
	applyingSnap          bool
	pendingSnap           *lansync.PendingSnapshot
	portBuf               string
	portLoaded            bool
	portHandle            ui.Handle
	portWasFocused        bool
	deviceNameBuf         string
	deviceNameLoaded      bool
	deviceNameHandle      ui.Handle
	deviceNameWasFocused  bool
	pairAddrBuf           string
	pairCodeBuf           string
	pairAddrHandle        ui.Handle
	pairCodeHandle        ui.Handle
	pairingBusy           bool
	testingPeerID         string
	editAliasPeerID       string
	editAliasBuf          string
	editAliasHandle       ui.Handle
	editAliasFocusPending bool
	editAliasWasFocused   bool
	confirmRemovePeerID   string
	confirmRemoveHandle   ui.Handle
	confirmRemoveTimer    *time.Timer
	lastAutoScan          time.Time
	localIPs              []string
	localIPsAt            time.Time
}

func (a *clipApp) lanOriginDisplayName(deviceID, fallbackName string) string {
	return lansync.ResolveOriginDisplayName(a.settings.LanSyncTrustedPeers, deviceID, fallbackName)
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
	return lansync.ConfigFromSettings(a.settings)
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
				a.setStatus(locales.SettingsLanSyncPairOK(a.lanOriginDisplayName(peer.DeviceID, peer.DeviceName)))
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
				a.setStatus(locales.LanSnapReceivedToast(a.lanOriginDisplayName(snap.OriginDeviceID, snap.OriginName), snap.ItemCount))
				if a.panel != nil && a.panel.IsVisible() {
					a.panel.Invalidate()
				}
			})
		},
		OnProbeUpdated: func() {
			a.runOnUI(func() {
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
	if !a.settings.LanSyncEnabled {
		if a.lanSync.mgr != nil {
			a.lanSync.mgr.Stop()
			a.lanSync.mgr.SetRuntimeOptions(a.lanSyncRuntimeOpts())
			_ = a.lanSync.mgr.UpdateConfig(a.lanSyncConfig())
		}
		return
	}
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
	if err := a.lanSync.mgr.Start(); err != nil {
		log.Printf("lan sync start: %v", err)
		a.setStatus(locales.SettingsLanSyncStartErr(err.Error()))
	}
}

func (a *clipApp) stopLanSync() {
	a.clearRemoveTrustedPeerConfirm()
	a.cancelPeerAliasEdit()
	a.dismissPendingLanSnapshot()
	if a.lanSync.mgr != nil {
		a.lanSync.mgr.Stop()
	}
}

func (a *clipApp) copyLanSyncText(text string) {
	if text == "" {
		return
	}
	a.clipWatch.markSelfCopyHash(store.TextContentHash(text, ""))
	if writeLanClipboardTextFn != nil {
		writeLanClipboardTextFn(text)
		a.clipWatch.captureIgnoreSeq()
	} else if mygo.App.IsReady() {
		mygo.Clipboard.WriteText(text)
		a.clipWatch.captureIgnoreSeq()
	}
}

func (a *clipApp) clearRemoveTrustedPeerConfirm() {
	if a.lanSync.confirmRemoveTimer != nil {
		a.lanSync.confirmRemoveTimer.Stop()
		a.lanSync.confirmRemoveTimer = nil
	}
	if a.lanSync.confirmRemovePeerID != "" {
		a.lanSync.confirmRemovePeerID = ""
		if a.panel != nil && a.panel.IsVisible() {
			a.panel.Invalidate()
		}
	}
}

func (a *clipApp) armOrRemoveTrustedPeer(deviceID string) {
	if deviceID == "" {
		return
	}
	if a.lanSync.confirmRemovePeerID == deviceID {
		a.removeTrustedPeer(deviceID)
		return
	}
	a.clearRemoveTrustedPeerConfirm()
	a.lanSync.confirmRemovePeerID = deviceID
	a.lanSync.confirmRemoveTimer = time.AfterFunc(lanPeerRemoveConfirmTTL, func() {
		a.runOnUI(func() {
			if a.lanSync.confirmRemovePeerID == deviceID {
				a.clearRemoveTrustedPeerConfirm()
			}
		})
	})
}

func (a *clipApp) upsertTrustedPeer(peer lansync.TrustedPeer) {
	a.settings.LanSyncTrustedPeers = lansync.UpsertStoredPeer(a.settings.LanSyncTrustedPeers, peer)
	if a.lanSync.mgr != nil {
		a.lanSync.mgr.UpsertTrustedPeer(peer)
	}
	a.persistSettings()
}

func (a *clipApp) setTrustedPeerAlias(deviceID, rawAlias string) {
	peers, changed := lansync.SetStoredPeerAlias(a.settings.LanSyncTrustedPeers, deviceID, rawAlias)
	if !changed {
		return
	}
	a.settings.LanSyncTrustedPeers = peers
	a.persistSettings()
}

func (a *clipApp) beginPeerAliasEdit(p store.LanTrustedPeer) {
	if a.lanSync.editAliasPeerID != "" && a.lanSync.editAliasPeerID != p.DeviceID {
		a.commitPeerAliasEdit()
	}
	a.clearRemoveTrustedPeerConfirm()
	a.lanSync.editAliasPeerID = p.DeviceID
	a.lanSync.editAliasBuf = p.Alias
	a.lanSync.editAliasFocusPending = true
	a.lanSync.editAliasWasFocused = false
	a.activatePanelForInput()
}

func (a *clipApp) commitPeerAliasEdit() {
	id := a.lanSync.editAliasPeerID
	if id == "" {
		return
	}
	raw := a.lanSync.editAliasBuf
	a.cancelPeerAliasEdit()
	a.setTrustedPeerAlias(id, raw)
}

func (a *clipApp) cancelPeerAliasEdit() {
	a.lanSync.editAliasPeerID = ""
	a.lanSync.editAliasBuf = ""
	a.lanSync.editAliasFocusPending = false
	a.lanSync.editAliasWasFocused = false
}

func (a *clipApp) flushLanSyncSettingsEdits() {
	a.clearRemoveTrustedPeerConfirm()
	a.commitPeerAliasEdit()
	if a.lanSync.deviceNameLoaded {
		a.applyLanSyncDeviceNameFromInput(a.lanSync.deviceNameBuf)
		a.lanSync.deviceNameWasFocused = false
	}
	if a.lanSync.portLoaded {
		a.applyLanSyncPortFromInput(a.lanSync.portBuf)
		a.lanSync.portWasFocused = false
	}
}

func (a *clipApp) removeTrustedPeer(deviceID string) {
	if a.lanSync.confirmRemovePeerID == deviceID {
		a.clearRemoveTrustedPeerConfirm()
	}
	if a.lanSync.editAliasPeerID == deviceID {
		a.cancelPeerAliasEdit()
	}
	a.settings.LanSyncTrustedPeers = lansync.RemoveStoredPeer(a.settings.LanSyncTrustedPeers, deviceID)
	if a.lanSync.mgr != nil {
		a.lanSync.mgr.RemoveTrustedPeer(deviceID)
	}
	a.persistSettings()
}

func (a *clipApp) syncPeerFromManager(peer lansync.TrustedPeer) {
	peers, changed := lansync.MergeStoredPeerUpdate(a.settings.LanSyncTrustedPeers, peer)
	if !changed {
		return
	}
	a.settings.LanSyncTrustedPeers = peers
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

func (a *clipApp) lanPeerProbeStatus(deviceID string) lansync.PeerProbeEntry {
	if !a.settings.LanSyncEnabled || a.lanSync.mgr == nil {
		return lansync.PeerProbeEntry{}
	}
	return a.lanSync.mgr.PeerProbeStatus(deviceID)
}

func (a *clipApp) cancelLanPeerProbes() {
	if a.lanSync.mgr != nil {
		a.lanSync.mgr.CancelPeerProbes()
	}
}

func (a *clipApp) probeLanSyncPeers(force bool) {
	if !a.settings.LanSyncEnabled || a.lanSync.mgr == nil {
		return
	}
	a.lanSync.mgr.ProbePeers(force)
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
	peers := lansync.ToTrustedPeers(targets)
	targetName := locales.LanMenuSendToAll()
	if len(targets) == 1 {
		targetName = lansync.PeerDisplayName(targets[0])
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
