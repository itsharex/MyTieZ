package app

import (
	"context"
	"errors"
	"log"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"mytiez/internal/lansync"
	"mytiez/internal/store"
	"mytiez/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	lanPeerProbeTimeout     = 1 * time.Second
	lanPeerProbeCacheTTL    = 2 * time.Second
	lanPeerRemoveConfirmTTL = 3 * time.Second
)

var writeLanClipboardTextFn func(string)

type lanPeerStatus uint8

const (
	lanPeerUnknown lanPeerStatus = iota
	lanPeerProbing
	lanPeerOnline
	lanPeerOffline
)

type lanPeerProbeEntry struct {
	status    lanPeerStatus
	latencyMs int64
	checkedAt time.Time
}

type lanPeerProbeState struct {
	mu      sync.Mutex
	entries map[string]lanPeerProbeEntry
	gen     uint64
	cancel  context.CancelFunc
}

func (p *lanPeerProbeState) get(deviceID string) lanPeerProbeEntry {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.entries == nil {
		return lanPeerProbeEntry{}
	}
	return p.entries[deviceID]
}

func (p *lanPeerProbeState) setResult(deviceID string, status lanPeerStatus, latencyMs int64, now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.entries == nil {
		p.entries = make(map[string]lanPeerProbeEntry)
	}
	p.entries[deviceID] = lanPeerProbeEntry{status: status, latencyMs: latencyMs, checkedAt: now}
}

func (p *lanPeerProbeState) markSeenOnline(deviceID string, now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.entries == nil {
		p.entries = make(map[string]lanPeerProbeEntry)
	}
	prev := p.entries[deviceID]
	latency := int64(0)
	if prev.status == lanPeerOnline {
		latency = prev.latencyMs
	}
	p.entries[deviceID] = lanPeerProbeEntry{status: lanPeerOnline, latencyMs: latency, checkedAt: now}
}

func (p *lanPeerProbeState) delete(deviceID string) {
	p.mu.Lock()
	delete(p.entries, deviceID)
	p.mu.Unlock()
}

func (p *lanPeerProbeState) cancelPending() {
	p.mu.Lock()
	cancel := p.cancel
	p.cancel = nil
	p.gen++
	for id, e := range p.entries {
		if e.status == lanPeerProbing {
			delete(p.entries, id)
		}
	}
	p.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (p *lanPeerProbeState) reset() {
	p.mu.Lock()
	cancel := p.cancel
	p.cancel = nil
	p.gen++
	clear(p.entries)
	p.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

type lanSyncState struct {
	mgr                 *lansync.Manager
	menuOpen            bool
	menuWasOpen         bool
	menuRoot            ui.Handle
	probes              lanPeerProbeState
	sendingSnap         bool
	applyingSnap        bool
	pendingSnap         *lansync.PendingSnapshot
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

func toLanPeer(p store.LanTrustedPeer) lansync.TrustedPeer {
	return lansync.TrustedPeer{
		DeviceID:   p.DeviceID,
		DeviceName: p.DeviceName,
		Addr:       p.Addr,
		KeyBase64:  p.KeyBase64,
		LastSeen:   p.LastSeen,
		LastSeq:    p.LastSeq,
	}
}

func fromLanPeer(p lansync.TrustedPeer) store.LanTrustedPeer {
	return store.LanTrustedPeer{
		DeviceID:   p.DeviceID,
		DeviceName: p.DeviceName,
		Addr:       p.Addr,
		KeyBase64:  p.KeyBase64,
		LastSeen:   p.LastSeen,
		LastSeq:    p.LastSeq,
	}
}

func defaultLanDeviceName() string {
	if host, err := os.Hostname(); err == nil && strings.TrimSpace(host) != "" {
		return strings.TrimSpace(host)
	}
	return "MyTieZ"
}

func (a *clipApp) lanOriginDisplayName(deviceID, fallbackName string) string {
	if id := strings.TrimSpace(deviceID); id != "" {
		if idx := slices.IndexFunc(a.settings.LanSyncTrustedPeers, func(p store.LanTrustedPeer) bool {
			return p.DeviceID == id
		}); idx >= 0 {
			return lanPeerDisplayName(a.settings.LanSyncTrustedPeers[idx])
		}
	}
	return strings.TrimSpace(fallbackName)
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
		peers[i] = toLanPeer(p)
	}
	return lansync.Config{
		Port:         port,
		DeviceID:     a.settings.LanSyncDeviceID,
		DeviceName:   store.TrimLanDisplayName(a.settings.LanSyncDeviceName),
		TrustedPeers: peers,
	}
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
		a.lanSync.probes.reset()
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
		a.settings.LanSyncEnabled = false
		a.persistSettings()
		a.setStatus(locales.SettingsLanSyncStartErr(err.Error()))
	}
}

func (a *clipApp) stopLanSync() {
	a.lanSync.probes.reset()
	a.clearRemoveTrustedPeerConfirm()
	if a.lanSync.mgr != nil {
		a.lanSync.mgr.Stop()
	}
	a.dismissPendingLanSnapshot()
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
	if a.lanSync.confirmRemovePeerID == deviceID {
		a.clearRemoveTrustedPeerConfirm()
		a.removeTrustedPeer(deviceID)
		return
	}
	if a.lanSync.confirmRemoveTimer != nil {
		a.lanSync.confirmRemoveTimer.Stop()
		a.lanSync.confirmRemoveTimer = nil
	}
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
	sp := fromLanPeer(peer)
	if idx := slices.IndexFunc(a.settings.LanSyncTrustedPeers, func(p store.LanTrustedPeer) bool { return p.DeviceID == sp.DeviceID }); idx >= 0 {
		prev := a.settings.LanSyncTrustedPeers[idx]
		sp.Alias = prev.Alias
		if sp.LastSeq == 0 {
			sp.LastSeq = prev.LastSeq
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

func (a *clipApp) setTrustedPeerAlias(deviceID, rawAlias string) {
	idx := slices.IndexFunc(a.settings.LanSyncTrustedPeers, func(p store.LanTrustedPeer) bool { return p.DeviceID == deviceID })
	if idx < 0 {
		return
	}
	alias := store.TrimLanDisplayName(rawAlias)
	if a.settings.LanSyncTrustedPeers[idx].Alias == alias {
		return
	}
	a.settings.LanSyncTrustedPeers[idx].Alias = alias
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

func (a *clipApp) removeTrustedPeer(deviceID string) {
	if a.lanSync.confirmRemovePeerID == deviceID {
		a.clearRemoveTrustedPeerConfirm()
	}
	if a.lanSync.editAliasPeerID == deviceID {
		a.cancelPeerAliasEdit()
	}
	a.settings.LanSyncTrustedPeers = slices.DeleteFunc(a.settings.LanSyncTrustedPeers, func(p store.LanTrustedPeer) bool { return p.DeviceID == deviceID })
	a.lanSync.probes.delete(deviceID)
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
	if peer.LastSeen > 0 && time.Since(time.UnixMilli(peer.LastSeen)) < lanPeerProbeCacheTTL {
		a.lanSync.probes.markSeenOnline(peer.DeviceID, time.Now())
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

func (a *clipApp) lanPeerProbeStatus(deviceID string) lanPeerProbeEntry {
	if !a.settings.LanSyncEnabled {
		return lanPeerProbeEntry{}
	}
	return a.lanSync.probes.get(deviceID)
}

func (a *clipApp) cancelLanPeerProbes() {
	a.lanSync.probes.cancelPending()
}

func (a *clipApp) probeLanSyncPeers(force bool) {
	if !a.settings.LanSyncEnabled || len(a.settings.LanSyncTrustedPeers) == 0 {
		return
	}
	mgr := a.lanSync.mgr
	if mgr == nil || !mgr.Running() {
		return
	}
	now := time.Now()
	peers := append([]store.LanTrustedPeer(nil), a.settings.LanSyncTrustedPeers...)

	p := &a.lanSync.probes
	p.mu.Lock()
	if p.entries == nil {
		p.entries = make(map[string]lanPeerProbeEntry, len(peers))
	}
	toProbe := make([]store.LanTrustedPeer, 0, len(peers))
	for _, peer := range peers {
		e := p.entries[peer.DeviceID]
		fresh := !force && !e.checkedAt.IsZero() && now.Sub(e.checkedAt) < lanPeerProbeCacheTTL &&
			(e.status == lanPeerOnline || e.status == lanPeerOffline)
		if fresh {
			continue
		}
		p.entries[peer.DeviceID] = lanPeerProbeEntry{status: lanPeerProbing}
		toProbe = append(toProbe, peer)
	}
	if len(toProbe) == 0 {
		p.mu.Unlock()
		return
	}
	prevCancel := p.cancel
	p.gen++
	gen := p.gen
	ctx, cancel := context.WithTimeout(context.Background(), lanPeerProbeTimeout)
	p.cancel = cancel
	p.mu.Unlock()
	if prevCancel != nil {
		prevCancel()
	}
	if a.panel != nil && a.panel.IsVisible() {
		a.panel.Invalidate()
	}

	var remaining atomic.Int32
	remaining.Store(int32(len(toProbe)))
	for _, peer := range toProbe {
		tp := peer
		go func() {
			defer func() {
				if remaining.Add(-1) == 0 {
					cancel()
				}
			}()
			start := time.Now()
			res, err := mgr.PingPeerContext(ctx, toLanPeer(tp))
			elapsed := max(int64(1), time.Since(start).Milliseconds())
			if errors.Is(ctx.Err(), context.Canceled) {
				return
			}
			now := time.Now()
			p.mu.Lock()
			if p.gen != gen {
				p.mu.Unlock()
				return
			}
			if err == nil {
				p.entries[tp.DeviceID] = lanPeerProbeEntry{
					status:    lanPeerOnline,
					latencyMs: elapsed,
					checkedAt: now,
				}
			} else {
				p.entries[tp.DeviceID] = lanPeerProbeEntry{
					status:    lanPeerOffline,
					checkedAt: now,
				}
			}
			p.mu.Unlock()

			a.runOnUI(func() {
				if err == nil && a.settings.LanSyncEnabled {
					a.syncPeerFromManager(lansync.TrustedPeer{
						DeviceID:   tp.DeviceID,
						DeviceName: res.DeviceName,
						LastSeen:   now.UnixMilli(),
					})
				}
				if a.panel != nil && a.panel.IsVisible() {
					a.panel.Invalidate()
				}
			})
		}()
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
		peers[i] = toLanPeer(p)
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
