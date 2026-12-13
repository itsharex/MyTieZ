package lansync

import (
	"os"
	"slices"
	"strconv"
	"strings"

	"mytiez/internal/store"
)

// ToTrustedPeer converts a persisted peer record into the transport-layer peer struct.
func ToTrustedPeer(p store.LanTrustedPeer) TrustedPeer {
	return TrustedPeer{
		DeviceID:   p.DeviceID,
		DeviceName: p.DeviceName,
		Addr:       p.Addr,
		KeyBase64:  p.KeyBase64,
		LastSeen:   p.LastSeen,
		LastSeq:    p.LastSeq,
	}
}

// ToTrustedPeers converts a slice of persisted peers into transport-layer peers.
func ToTrustedPeers(peers []store.LanTrustedPeer) []TrustedPeer {
	if len(peers) == 0 {
		return nil
	}
	out := make([]TrustedPeer, len(peers))
	for i, p := range peers {
		out[i] = ToTrustedPeer(p)
	}
	return out
}

// FromTrustedPeer converts a transport-layer peer into a persisted peer record.
func FromTrustedPeer(p TrustedPeer) store.LanTrustedPeer {
	return store.LanTrustedPeer{
		DeviceID:   p.DeviceID,
		DeviceName: store.TrimLanDisplayName(p.DeviceName),
		Addr:       p.Addr,
		KeyBase64:  p.KeyBase64,
		LastSeen:   p.LastSeen,
		LastSeq:    p.LastSeq,
	}
}

// ConfigFromSettings builds a transport Config from persisted app settings.
func ConfigFromSettings(cfg store.Settings) Config {
	port := cfg.LanSyncPort
	if port <= 0 || port > 65535 {
		port = DefaultPort
	}
	return Config{
		Port:         port,
		DeviceID:     cfg.LanSyncDeviceID,
		DeviceName:   store.TrimLanDisplayName(cfg.LanSyncDeviceName),
		TrustedPeers: ToTrustedPeers(cfg.LanSyncTrustedPeers),
	}
}

// DefaultDeviceName returns the fallback local hostname announced when no custom name is set.
func DefaultDeviceName() string {
	if host, err := os.Hostname(); err == nil && strings.TrimSpace(host) != "" {
		return strings.TrimSpace(host)
	}
	return "MyTieZ"
}

// ParsePort parses a user-entered listen port, falling back to DefaultPort if invalid.
func ParsePort(raw string) int {
	port, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || port <= 0 || port > 65535 {
		return DefaultPort
	}
	return port
}

// PeerDisplayName returns the user-visible label for a paired peer (Alias -> DeviceName -> DeviceID).
func PeerDisplayName(p store.LanTrustedPeer) string {
	if alias := strings.TrimSpace(p.Alias); alias != "" {
		return alias
	}
	if name := strings.TrimSpace(p.DeviceName); name != "" {
		return name
	}
	return p.DeviceID
}

// ResolveOriginDisplayName resolves a remote origin label, preferring the current paired peer alias.
func ResolveOriginDisplayName(peers []store.LanTrustedPeer, deviceID, fallbackName string) string {
	if id := strings.TrimSpace(deviceID); id != "" {
		if idx := slices.IndexFunc(peers, func(p store.LanTrustedPeer) bool { return p.DeviceID == id }); idx >= 0 {
			return PeerDisplayName(peers[idx])
		}
	}
	return strings.TrimSpace(fallbackName)
}

// UpsertStoredPeer inserts or updates a paired peer while preserving any existing local alias and cursor.
func UpsertStoredPeer(peers []store.LanTrustedPeer, incoming TrustedPeer) []store.LanTrustedPeer {
	sp := FromTrustedPeer(incoming)
	if idx := slices.IndexFunc(peers, func(p store.LanTrustedPeer) bool { return p.DeviceID == sp.DeviceID }); idx >= 0 {
		prev := peers[idx]
		sp.Alias = prev.Alias
		if sp.LastSeq == 0 {
			sp.LastSeq = prev.LastSeq
		}
		peers[idx] = sp
		return peers
	}
	return append(peers, sp)
}

// MergeStoredPeerUpdate merges remote metadata (address, hostname, last-seen, cursor) without touching local alias.
func MergeStoredPeerUpdate(peers []store.LanTrustedPeer, update TrustedPeer) ([]store.LanTrustedPeer, bool) {
	idx := slices.IndexFunc(peers, func(p store.LanTrustedPeer) bool { return p.DeviceID == update.DeviceID })
	if idx < 0 {
		return peers, false
	}
	p, orig := peers[idx], peers[idx]
	if update.Addr != "" {
		p.Addr = update.Addr
	}
	if name := store.TrimLanDisplayName(update.DeviceName); name != "" {
		p.DeviceName = name
	}
	p.LastSeen = max(p.LastSeen, update.LastSeen)
	p.LastSeq = max(p.LastSeq, update.LastSeq)
	if p == orig {
		return peers, false
	}
	peers[idx] = p
	return peers, true
}

// SetStoredPeerAlias updates a paired peer's local display alias and reports whether it changed.
func SetStoredPeerAlias(peers []store.LanTrustedPeer, deviceID, rawAlias string) ([]store.LanTrustedPeer, bool) {
	idx := slices.IndexFunc(peers, func(p store.LanTrustedPeer) bool { return p.DeviceID == deviceID })
	if idx < 0 {
		return peers, false
	}
	alias := store.TrimLanDisplayName(rawAlias)
	if peers[idx].Alias == alias {
		return peers, false
	}
	peers[idx].Alias = alias
	return peers, true
}

// RemoveStoredPeer removes a paired peer by device ID.
func RemoveStoredPeer(peers []store.LanTrustedPeer, deviceID string) []store.LanTrustedPeer {
	return slices.DeleteFunc(peers, func(p store.LanTrustedPeer) bool { return p.DeviceID == deviceID })
}

// UnpairedDiscoveredPeers returns recently discovered LAN devices that are not yet trusted.
func (m *Manager) UnpairedDiscoveredPeers() []DiscoveredPeer {
	all := m.svc.DiscoveredPeers()
	if len(all) == 0 {
		return nil
	}
	out := make([]DiscoveredPeer, 0, len(all))
	for _, dp := range all {
		if _, paired := m.svc.Peer(dp.DeviceID); !paired {
			out = append(out, dp)
		}
	}
	return out
}
