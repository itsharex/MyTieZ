package lansync

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"
)

const (
	PeerProbeTimeout  = 1 * time.Second
	PeerProbeCacheTTL = 2 * time.Second
)

// PeerStatus represents the lightweight reachability state of a paired peer.
type PeerStatus uint8

const (
	PeerUnknown PeerStatus = iota
	PeerProbing
	PeerOnline
	PeerOffline
)

// PeerProbeEntry records the latest reachability probe result for one peer.
type PeerProbeEntry struct {
	Status    PeerStatus
	LatencyMs int64
	CheckedAt time.Time
}

type peerProbeState struct {
	mu      sync.Mutex
	entries map[string]PeerProbeEntry
	gen     uint64
	cancel  context.CancelFunc
}

func (p *peerProbeState) get(deviceID string) PeerProbeEntry {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.entries == nil {
		return PeerProbeEntry{}
	}
	return p.entries[deviceID]
}

func (p *peerProbeState) setResult(deviceID string, status PeerStatus, latencyMs int64, now time.Time) {
	if deviceID == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.entries == nil {
		p.entries = make(map[string]PeerProbeEntry)
	}
	p.entries[deviceID] = PeerProbeEntry{Status: status, LatencyMs: latencyMs, CheckedAt: now}
}

func (p *peerProbeState) markSeenOnline(deviceID string, now time.Time) {
	if deviceID == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.entries == nil {
		p.entries = make(map[string]PeerProbeEntry)
	}
	prev := p.entries[deviceID]
	latency := int64(0)
	if prev.Status == PeerOnline {
		latency = prev.LatencyMs
	}
	p.entries[deviceID] = PeerProbeEntry{Status: PeerOnline, LatencyMs: latency, CheckedAt: now}
}

func (p *peerProbeState) delete(deviceID string) {
	p.mu.Lock()
	delete(p.entries, deviceID)
	p.mu.Unlock()
}

func (p *peerProbeState) retain(peers []TrustedPeer) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.entries) == 0 {
		return
	}
	keep := make(map[string]struct{}, len(peers))
	for _, peer := range peers {
		if id := peer.DeviceID; id != "" {
			keep[id] = struct{}{}
		}
	}
	for id := range p.entries {
		if _, ok := keep[id]; !ok {
			delete(p.entries, id)
		}
	}
}

func (p *peerProbeState) cancelPending() {
	p.mu.Lock()
	cancel := p.cancel
	p.cancel = nil
	p.gen++
	for id, e := range p.entries {
		if e.Status == PeerProbing {
			delete(p.entries, id)
		}
	}
	p.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (p *peerProbeState) reset() {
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

func (m *Manager) notifyProbeUpdated() {
	if m.cb.OnProbeUpdated != nil {
		m.cb.OnProbeUpdated()
	}
}

// PeerProbeStatus returns the latest cached reachability status for a paired peer.
func (m *Manager) PeerProbeStatus(deviceID string) PeerProbeEntry {
	return m.probes.get(deviceID)
}

// CancelPeerProbes cancels any in-flight probes and clears provisional probing states.
func (m *Manager) CancelPeerProbes() {
	m.probes.cancelPending()
}

// ResetPeerProbes cancels any in-flight probes and clears all cached probe results.
func (m *Manager) ResetPeerProbes() {
	m.probes.reset()
}

// MarkPeerSeenOnline refreshes the probe cache when a peer is recently observed via live sync.
func (m *Manager) MarkPeerSeenOnline(deviceID string, lastSeenMillis int64) {
	if lastSeenMillis > 0 && time.Since(time.UnixMilli(lastSeenMillis)) < PeerProbeCacheTTL {
		m.probes.markSeenOnline(deviceID, time.Now())
	}
}

// ProbePeers runs concurrent short-timeout /sync/ping probes against all trusted peers
// whose cached status is stale (or all peers when force is true).
func (m *Manager) ProbePeers(force bool) {
	if !m.svc.Running() {
		return
	}
	peers := m.svc.TrustedPeers()
	if len(peers) == 0 {
		return
	}
	now := time.Now()
	p := &m.probes
	p.mu.Lock()
	if p.entries == nil {
		p.entries = make(map[string]PeerProbeEntry, len(peers))
	}
	toProbe := make([]TrustedPeer, 0, len(peers))
	hasNewWork := false
	for _, peer := range peers {
		e := p.entries[peer.DeviceID]
		fresh := !force && !e.CheckedAt.IsZero() && now.Sub(e.CheckedAt) < PeerProbeCacheTTL &&
			(e.Status == PeerOnline || e.Status == PeerOffline)
		if fresh {
			continue
		}
		if force || e.Status != PeerProbing {
			hasNewWork = true
		}
		toProbe = append(toProbe, peer)
	}
	if len(toProbe) == 0 || !hasNewWork {
		p.mu.Unlock()
		return
	}
	for _, peer := range toProbe {
		p.entries[peer.DeviceID] = PeerProbeEntry{Status: PeerProbing}
	}
	prevCancel := p.cancel
	p.gen++
	gen := p.gen
	ctx, cancel := context.WithTimeout(context.Background(), PeerProbeTimeout)
	p.cancel = cancel
	p.mu.Unlock()
	if prevCancel != nil {
		prevCancel()
	}
	m.notifyProbeUpdated()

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
			res, err := m.svc.PingPeerContext(ctx, tp)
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
				p.entries[tp.DeviceID] = PeerProbeEntry{
					Status:    PeerOnline,
					LatencyMs: elapsed,
					CheckedAt: now,
				}
			} else {
				p.entries[tp.DeviceID] = PeerProbeEntry{
					Status:    PeerOffline,
					CheckedAt: now,
				}
			}
			p.mu.Unlock()

			if err == nil {
				if updated, changed := m.svc.UpdatePeerProgress(tp.DeviceID, "", res.DeviceName, now.UnixMilli(), 0); changed && m.cb.OnPeerUpdated != nil {
					m.cb.OnPeerUpdated(updated)
				}
			}
			m.notifyProbeUpdated()
		}()
	}
}
