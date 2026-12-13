package lansync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"mytiez/internal/store"
)

const (
	recentHashLimit = 32
	recentHashTTL   = 5 * time.Second
)

// RuntimeOptions controls how Manager persists and filters synced clipboard items.
type RuntimeOptions struct {
	Deduplicate bool
	MaxHistory  int
	SyncImages  bool
	SelfID      string
	UpdateText  store.UpdateTextOptions
}

// PendingSnapshot describes a validated full-history snapshot awaiting user action.
type PendingSnapshot struct {
	OriginDeviceID string
	OriginName     string
	ZipPath        string
	ItemCount      int
	ImageCount     int
	ReceivedAt     int64
}

// SnapshotSendReport summarizes a full-history broadcast to one or more peers.
type SnapshotSendReport struct {
	ItemCount  int
	SentCount  int
	TotalCount int
	FirstErr   error
}

// ManagerCallbacks delivers host-level UI notifications (clipboard write, view refresh, settings persist).
type ManagerCallbacks struct {
	OnItemSaved     func(item store.ClipItem, writeClipboard bool)
	OnItemMutated   func(ev ItemEvent, itemID int64)
	OnPaired        func(peer TrustedPeer)
	OnPeerUpdated   func(peer TrustedPeer)
	OnDiscovered    func(dp DiscoveredPeer)
	OnSnapshotReady func(snap PendingSnapshot)
	OnProbeUpdated  func()
}

// Manager bridges the encrypted LAN transport (Service) with persistent clipboard storage (store.Store).
type Manager struct {
	svc    *Service
	st     *store.Store
	cb     ManagerCallbacks
	probes peerProbeState

	mu           sync.Mutex
	opts         RuntimeOptions
	recentRemote map[string]time.Time
}

// NewManager creates a store-backed LAN sync coordinator.
func NewManager(st *store.Store, cfg Config, opts RuntimeOptions, cb ManagerCallbacks) *Manager {
	m := &Manager{
		st:           st,
		cb:           cb,
		opts:         opts,
		recentRemote: make(map[string]time.Time, recentHashLimit),
	}
	m.svc = NewService(m.bindServiceConfig(cfg))
	return m
}

func (m *Manager) bindServiceConfig(cfg Config) Config {
	cfg.OnReceive = func(p Payload) { m.handleReceive(p, true) }
	cfg.OnCatchUpReceive = func(p Payload) { m.handleReceive(p, false) }
	cfg.OnSnapshotReceive = m.handleSnapshotReceive
	cfg.OnItemEvent = m.handleItemEvent
	cfg.OnPaired = func(peer TrustedPeer) {
		if m.cb.OnPaired != nil {
			m.cb.OnPaired(peer)
		}
	}
	cfg.OnPeerSeen = func(peer TrustedPeer, changed bool) {
		m.MarkPeerSeenOnline(peer.DeviceID, peer.LastSeen)
		if changed && m.cb.OnPeerUpdated != nil {
			m.cb.OnPeerUpdated(peer)
		}
	}
	cfg.OnDiscovered = func(dp DiscoveredPeer) {
		if m.cb.OnDiscovered != nil {
			m.cb.OnDiscovered(dp)
		}
	}
	cfg.OnListSince = m.handleListSince
	cfg.OnLatestSeq = m.handleLatestSeq
	return cfg
}

// Service returns the underlying transport service (primarily for low-level inspection/tests).
func (m *Manager) Service() *Service { return m.svc }

func (m *Manager) SetRuntimeOptions(opts RuntimeOptions) {
	m.mu.Lock()
	m.opts = opts
	m.mu.Unlock()
}

func (m *Manager) runtimeOptions() RuntimeOptions {
	m.mu.Lock()
	opts := m.opts
	m.mu.Unlock()
	return opts
}

func (m *Manager) UpdateConfig(cfg Config) error {
	if err := m.svc.UpdateConfig(m.bindServiceConfig(cfg)); err != nil {
		return err
	}
	m.probes.retain(cfg.TrustedPeers)
	return nil
}

func (m *Manager) Start() error { return m.svc.Start() }
func (m *Manager) Stop() {
	m.probes.reset()
	m.svc.Stop()
}
func (m *Manager) Running() bool                     { return m.svc.Running() }
func (m *Manager) ListenPort() int                   { return m.svc.ListenPort() }
func (m *Manager) UpsertTrustedPeer(p TrustedPeer)   { m.svc.UpsertTrustedPeer(p) }
func (m *Manager) RemoveTrustedPeer(id string) {
	m.probes.delete(id)
	m.svc.RemoveTrustedPeer(id)
}
func (m *Manager) TrustedPeers() []TrustedPeer                       { return m.svc.TrustedPeers() }
func (m *Manager) DiscoveredPeers() []DiscoveredPeer                 { return m.svc.DiscoveredPeers() }
func (m *Manager) StartPairing(ttl time.Duration) (string, time.Time, error) { return m.svc.StartPairing(ttl) }
func (m *Manager) StopPairing()                                      { m.svc.StopPairing() }
func (m *Manager) PairingStatus() (string, time.Time, bool)          { return m.svc.PairingStatus() }
func (m *Manager) PairWithPeer(addr, code string) (TrustedPeer, error) { return m.svc.PairWithPeer(addr, code) }
func (m *Manager) PingPeer(peer TrustedPeer) (PingResponse, error) {
	start := time.Now()
	res, err := m.svc.PingPeer(peer)
	elapsed := max(int64(1), time.Since(start).Milliseconds())
	now := time.Now()
	if err != nil {
		m.probes.setResult(peer.DeviceID, PeerOffline, 0, now)
	} else {
		m.probes.setResult(peer.DeviceID, PeerOnline, elapsed, now)
		if updated, changed := m.svc.UpdatePeerProgress(peer.DeviceID, "", res.DeviceName, now.UnixMilli(), 0); changed && m.cb.OnPeerUpdated != nil {
			m.cb.OnPeerUpdated(updated)
		}
	}
	m.notifyProbeUpdated()
	return res, err
}
func (m *Manager) PingPeerContext(ctx context.Context, peer TrustedPeer) (PingResponse, error) {
	return m.svc.PingPeerContext(ctx, peer)
}

func (m *Manager) PeerLastSeq(deviceID string) int64 {
	if p, ok := m.svc.Peer(deviceID); ok {
		return p.LastSeq
	}
	return 0
}

// ReceiveCatchUp feeds a catch-up payload through Manager persistence without writing the system clipboard.
func (m *Manager) ReceiveCatchUp(p Payload) { m.handleReceive(p, false) }

func (m *Manager) RefreshDiscovery() {
	if m.svc.Running() {
		go func() {
			m.svc.TriggerDiscovery()
			m.svc.CatchUpAllPeers()
		}()
	}
}

func (m *Manager) MarkReceived(h string) {
	if h == "" {
		return
	}
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.recentRemote == nil {
		m.recentRemote = make(map[string]time.Time, recentHashLimit)
	}
	if len(m.recentRemote) >= recentHashLimit {
		for k, exp := range m.recentRemote {
			if !now.Before(exp) {
				delete(m.recentRemote, k)
			}
		}
		if len(m.recentRemote) >= recentHashLimit {
			clear(m.recentRemote)
		}
	}
	m.recentRemote[h] = now.Add(recentHashTTL)
}

func (m *Manager) WasRecentlyReceived(h string) bool {
	if h == "" {
		return false
	}
	m.mu.Lock()
	exp, ok := m.recentRemote[h]
	m.mu.Unlock()
	return ok && time.Now().Before(exp)
}

func (m *Manager) handleLatestSeq() int64 {
	if m.st == nil {
		return 0
	}
	id, _ := m.st.LatestLocalID(m.runtimeOptions().SyncImages)
	return id
}

func (m *Manager) handleListSince(afterSeq int64, limit int) []Payload {
	if m.st == nil {
		return nil
	}
	syncImages := m.runtimeOptions().SyncImages
	items, err := m.st.ListLocalSinceID(afterSeq, limit, syncImages)
	if err != nil || len(items) == 0 {
		return nil
	}
	out := make([]Payload, 0, len(items))
	for _, it := range items {
		if p, ok := BuildPayload(it, syncImages); ok {
			out = append(out, p)
		}
	}
	return out
}

// BuildPayload converts a stored ClipItem into a wire Payload when syncable.
func BuildPayload(item store.ClipItem, syncImages bool) (Payload, bool) {
	switch item.Kind {
	case store.KindText, store.KindRichText, store.KindURL, store.KindCode:
		if normText := NormalizeText(item.Text); strings.TrimSpace(normText) != "" {
			return Payload{
				Seq: item.ID, Kind: string(item.Kind), Content: normText,
				HTMLContent: NormalizeText(item.HTML), CreatedAt: item.CreatedAt.UnixMilli(),
			}, true
		}
	case store.KindImage:
		if syncImages && item.ImagePath != "" {
			if raw, err := os.ReadFile(item.ImagePath); err == nil && len(raw) > 0 {
				return Payload{Seq: item.ID, Kind: string(store.KindImage), ImageBytes: raw, CreatedAt: item.CreatedAt.UnixMilli()}, true
			}
		}
	}
	return Payload{}, false
}

// ItemHashes returns all cross-OS line-ending content hash variants for item mutation matching.
func ItemHashes(item store.ClipItem) []string {
	if item.Kind == store.KindFile || item.Hash == "" {
		return nil
	}
	hashes := []string{item.Hash}
	if item.Kind != store.KindImage {
		normText, normHTML := NormalizeText(item.Text), NormalizeText(item.HTML)
		if nh := store.TextContentHash(normText, normHTML); nh != "" && !slices.Contains(hashes, nh) {
			hashes = append(hashes, nh)
		}
		if strings.Contains(normText, "\n") || strings.Contains(normHTML, "\n") {
			crlfText := strings.ReplaceAll(normText, "\n", "\r\n")
			crlfHTML := strings.ReplaceAll(normHTML, "\n", "\r\n")
			if ch := store.TextContentHash(crlfText, crlfHTML); ch != "" && !slices.Contains(hashes, ch) {
				hashes = append(hashes, ch)
			}
		}
	}
	return hashes
}

// PushItem loads an item from store and pushes it to trusted peers, preventing relay loops.
func (m *Manager) PushItem(id int64, fromHistory bool) error {
	if m.st == nil || id <= 0 || !m.svc.Running() {
		return nil
	}
	item, err := m.st.GetByID(id)
	if err != nil {
		return nil
	}
	excludePeerID := ""
	if !fromHistory {
		if item.OriginDeviceID != "" || m.WasRecentlyReceived(item.Hash) {
			return nil
		}
		if item.Kind != store.KindImage && m.WasRecentlyReceived(store.TextContentHash(NormalizeText(item.Text), NormalizeText(item.HTML))) {
			return nil
		}
	} else if item.OriginDeviceID != "" {
		excludePeerID = item.OriginDeviceID
	}
	if payload, ok := BuildPayload(item, m.runtimeOptions().SyncImages); ok {
		return m.svc.PushExcept(payload, excludePeerID)
	}
	return nil
}

// SnapshotForEvent loads a syncable item snapshot before a local mutation (pin/tags/edit/delete).
func (m *Manager) SnapshotForEvent(id int64) (store.ClipItem, bool) {
	if m.st == nil || id <= 0 {
		return store.ClipItem{}, false
	}
	item, err := m.st.GetByID(id)
	if err != nil || item.Kind == store.KindFile {
		return store.ClipItem{}, false
	}
	return item, true
}

// PushItemEvent broadcasts a single-item metadata/content mutation to trusted peers.
func (m *Manager) PushItemEvent(item store.ClipItem, action string, pinned bool, tags []string, newText string) {
	if item.Kind == store.KindFile || !m.svc.Running() {
		return
	}
	hashes := ItemHashes(item)
	if len(hashes) == 0 {
		return
	}
	_ = m.svc.PushEvent(ItemEvent{
		Action: action,
		Kind:   string(item.Kind),
		Hashes: hashes,
		Pinned: pinned,
		Tags:   tags,
		Text:   NormalizeText(newText),
	})
}

func (m *Manager) handleReceive(p Payload, live bool) {
	if m.st == nil {
		return
	}
	rt := m.runtimeOptions()
	opts := store.SaveOptions{
		Deduplicate: rt.Deduplicate, MaxHistory: rt.MaxHistory,
		SourceApp: p.OriginName, OriginDeviceID: p.OriginDeviceID, OriginDeviceName: p.OriginName,
	}
	var (
		item store.ClipItem
		err  error
	)
	if store.ClipKind(p.Kind) == store.KindImage {
		if !rt.SyncImages || len(p.ImageBytes) == 0 {
			return
		}
		sum := sha256.Sum256(p.ImageBytes)
		m.MarkReceived(hex.EncodeToString(sum[:]))
		item, err = m.st.SaveImage(p.ImageBytes, opts)
	} else {
		normText, normHTML := NormalizeText(p.Content), NormalizeText(p.HTMLContent)
		if strings.TrimSpace(normText) == "" {
			return
		}
		opts.HTML = normHTML
		m.MarkReceived(store.TextContentHash(normText, normHTML))
		item, err = m.st.SaveText(normText, opts)
	}
	if err != nil {
		log.Printf("lan sync save received item: %v", err)
		return
	}
	m.MarkReceived(item.Hash)

	if p.OriginDeviceID != "" {
		nowMs := time.Now().UnixMilli()
		m.MarkPeerSeenOnline(p.OriginDeviceID, nowMs)
		seqToAdvance := p.Seq
		triggerCatchUp := false
		if live && p.Seq > 0 {
			if cur, ok := m.svc.Peer(p.OriginDeviceID); ok && cur.LastSeq > 0 && p.Seq > cur.LastSeq+1 {
				seqToAdvance = 0
				triggerCatchUp = true
			}
		}
		if updated, changed := m.svc.UpdatePeerProgress(p.OriginDeviceID, "", p.OriginName, nowMs, seqToAdvance); changed && m.cb.OnPeerUpdated != nil {
			m.cb.OnPeerUpdated(updated)
		}
		if triggerCatchUp {
			m.svc.CatchUpPeer(p.OriginDeviceID)
		}
	}
	if m.cb.OnItemSaved != nil {
		m.cb.OnItemSaved(item, live)
	}
}

func (m *Manager) handleItemEvent(ev ItemEvent) {
	if m.st == nil || len(ev.Hashes) == 0 {
		return
	}
	id, err := m.st.FindIDByHashes(store.ClipKind(ev.Kind), ev.Hashes)
	if err != nil {
		return
	}
	switch ev.Action {
	case "pin":
		if err := m.st.SetPinned(id, ev.Pinned); err != nil {
			log.Printf("lan sync apply pin: %v", err)
			return
		}
	case "tags":
		if _, err := m.st.UpdateTags(id, ev.Tags); err != nil {
			log.Printf("lan sync apply tags: %v", err)
			return
		}
	case "edit":
		norm := NormalizeText(ev.Text)
		if strings.TrimSpace(norm) == "" {
			return
		}
		if _, err := m.st.UpdateText(id, norm, m.runtimeOptions().UpdateText); err != nil {
			log.Printf("lan sync apply edit: %v", err)
			return
		}
	case "delete":
		if err := m.st.Delete(id); err != nil {
			log.Printf("lan sync apply delete: %v", err)
			return
		}
	default:
		return
	}
	if m.cb.OnItemMutated != nil {
		m.cb.OnItemMutated(ev, id)
	}
}

func snapshotExcludedKinds(syncImages bool) []store.ClipKind {
	if syncImages {
		return []store.ClipKind{store.KindFile}
	}
	return []store.ClipKind{store.KindFile, store.KindImage}
}

func (m *Manager) handleSnapshotReceive(snap HistorySnapshot) {
	manifest, err := store.InspectBackupZip(snap.ZipPath)
	if err != nil {
		_ = os.Remove(snap.ZipPath)
		log.Printf("lan sync inspect snapshot: %v", err)
		return
	}
	name := strings.TrimSpace(snap.OriginName)
	if name == "" {
		name = snap.OriginDeviceID
	}
	if m.cb.OnSnapshotReady != nil {
		m.cb.OnSnapshotReady(PendingSnapshot{
			OriginDeviceID: snap.OriginDeviceID,
			OriginName:     name,
			ZipPath:        snap.ZipPath,
			ItemCount:      manifest.ItemCount,
			ImageCount:     manifest.ImageCount,
			ReceivedAt:     snap.ReceivedAt,
		})
	} else {
		_ = os.Remove(snap.ZipPath)
	}
}

// SendAllHistory exports a filtered backup zip and streams it to each target peer.
func (m *Manager) SendAllHistory(targets []TrustedPeer) SnapshotSendReport {
	report := SnapshotSendReport{TotalCount: len(targets)}
	if m.st == nil || !m.svc.Running() || len(targets) == 0 {
		return report
	}
	tmp, err := os.CreateTemp("", "mytiez-lan-export-*.zip")
	if err != nil {
		report.FirstErr = err
		return report
	}
	tmpPath := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(tmpPath)

	expRes, err := m.st.ExportBackupZipWithOptions(tmpPath, "", store.ExportBackupOptions{
		ExcludeKinds: snapshotExcludedKinds(m.runtimeOptions().SyncImages),
	})
	if err != nil {
		report.FirstErr = err
		return report
	}
	report.ItemCount = expRes.ItemCount
	for _, p := range targets {
		if sendErr := m.svc.SendSnapshot(p, tmpPath); sendErr != nil {
			if report.FirstErr == nil {
				report.FirstErr = sendErr
			}
		} else {
			report.SentCount++
		}
	}
	return report
}

// ApplySnapshot imports a pending snapshot into store and removes the temporary zip file.
func (m *Manager) ApplySnapshot(snap PendingSnapshot, replace bool) (store.ImportResult, error) {
	if snap.ZipPath != "" {
		defer os.Remove(snap.ZipPath)
	}
	if m.st == nil {
		return store.ImportResult{}, nil
	}
	rt := m.runtimeOptions()
	return m.st.ImportBackupZipWithOptions(snap.ZipPath, "", store.ImportBackupOptions{
		Replace:                 replace,
		DefaultOriginDeviceID:   snap.OriginDeviceID,
		DefaultOriginDeviceName: snap.OriginName,
		SelfDeviceID:            rt.SelfID,
		ExcludeKinds:            snapshotExcludedKinds(rt.SyncImages),
	})
}

// DismissSnapshot deletes the temporary zip file of a pending snapshot.
func DismissSnapshot(snap *PendingSnapshot) {
	if snap != nil && snap.ZipPath != "" {
		_ = os.Remove(snap.ZipPath)
	}
}
