package lansync

import (
	"encoding/json"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"
)

func (s *Service) TriggerDiscovery() {
	s.sendDiscoveryBroadcast("probe")
	s.mu.Lock()
	if s.probeRetryTimer != nil {
		s.probeRetryTimer.Stop()
		s.probeRetryTimer = nil
	}
	if s.running && s.udpConn != nil {
		s.probeRetryTimer = time.AfterFunc(discoveryProbeRetryDelay, func() {
			s.sendDiscoveryBroadcast("probe")
		})
	}
	s.mu.Unlock()
}

func (s *Service) AnnounceOnline() { s.sendDiscoveryBroadcast("announce") }

func (s *Service) stopDiscoveryLocked() {
	if s.probeRetryTimer != nil {
		s.probeRetryTimer.Stop()
		s.probeRetryTimer = nil
	}
	if s.udpConn != nil {
		_ = s.udpConn.Close()
		s.udpConn = nil
	}
}

func (s *Service) startDiscoveryLocked() {
	if s.cfg.DiscoveryPort < 0 {
		return
	}
	bindAddr := strings.TrimSpace(s.cfg.DiscoveryBindAddr)
	if bindAddr == "" {
		port := s.cfg.DiscoveryPort
		if port == 0 {
			port = DefaultDiscoveryPort
		}
		bindAddr = fmt.Sprintf("0.0.0.0:%d", port)
	}
	if udpAddr, err := net.ResolveUDPAddr("udp4", bindAddr); err == nil {
		if conn, err := net.ListenUDP("udp4", udpAddr); err == nil {
			s.udpConn = conn
			go s.discoveryReadLoop(conn)
		}
	}
}

func (s *Service) DiscoveryAddr() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.udpConn == nil {
		return ""
	}
	return s.udpConn.LocalAddr().String()
}

func (s *Service) DiscoveredPeers() []DiscoveredPeer {
	cutoff := s.nowFn().Add(-discoveryPeerTTL).UnixMilli()
	s.mu.RLock()
	out := make([]DiscoveredPeer, 0, len(s.discovered))
	for _, p := range s.discovered {
		if p.LastSeen >= cutoff {
			out = append(out, p)
		}
	}
	s.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].LastSeen != out[j].LastSeen {
			return out[i].LastSeen > out[j].LastSeen
		}
		return out[i].DeviceID < out[j].DeviceID
	})
	return out
}

func (s *Service) buildDiscoveryPacket(kind string) ([]byte, bool) {
	_, _, pairing := s.PairingStatus()
	port := s.ListenPort()
	s.mu.RLock()
	running, selfID, selfName := s.running, s.cfg.DeviceID, s.cfg.DeviceName
	s.mu.RUnlock()
	if !running || selfID == "" {
		return nil, false
	}
	b, err := json.Marshal(discoveryPacket{Type: kind, Protocol: protocolVersion, DeviceID: selfID, DeviceName: selfName, Port: port, Pairing: pairing})
	return b, err == nil
}

func (s *Service) sendDiscoveryBroadcast(kind string) {
	data, ok := s.buildDiscoveryPacket(kind)
	if !ok {
		return
	}
	s.mu.RLock()
	conn, targets, port := s.udpConn, append([]string(nil), s.cfg.DiscoveryTargets...), s.cfg.DiscoveryPort
	s.mu.RUnlock()
	if conn == nil {
		return
	}
	if len(targets) == 0 {
		if port <= 0 {
			port = DefaultDiscoveryPort
		}
		targets = localBroadcastAddrs(port)
	}
	for _, t := range targets {
		if addr, err := net.ResolveUDPAddr("udp4", t); err == nil {
			_, _ = conn.WriteToUDP(data, addr)
		}
	}
}

func (s *Service) discoveryReadLoop(conn *net.UDPConn) {
	buf := make([]byte, discoveryMaxPacketBytes)
	for {
		n, from, err := conn.ReadFromUDP(buf)
		if err != nil {
			return
		}
		if n > 0 && from != nil && IsPrivateOrLocalIP(from.IP) {
			s.handleDiscoveryPacket(conn, buf[:n], from)
		}
	}
}

func (s *Service) handleDiscoveryPacket(conn *net.UDPConn, raw []byte, from *net.UDPAddr) {
	var pkt discoveryPacket
	if err := json.Unmarshal(raw, &pkt); err != nil || pkt.Protocol != protocolVersion || pkt.DeviceID == "" || pkt.Port <= 0 || pkt.Port > 65535 {
		return
	}
	now := s.nowFn()
	fromIP := from.IP.String()
	peerAddr := net.JoinHostPort(fromIP, strconv.Itoa(pkt.Port))
	dp := DiscoveredPeer{DeviceID: pkt.DeviceID, DeviceName: strings.TrimSpace(pkt.DeviceName), Addr: peerAddr, Pairing: pkt.Pairing, LastSeen: now.UnixMilli()}

	allowProbeReply := false
	s.mu.Lock()
	if pkt.DeviceID == s.cfg.DeviceID {
		s.mu.Unlock()
		return
	}
	tp, isTrusted := s.peers[pkt.DeviceID]
	onDiscovered := s.cfg.OnDiscovered
	if dp.DeviceName == "" {
		if cur, ok := s.discovered[dp.DeviceID]; ok && cur.DeviceName != "" {
			dp.DeviceName = cur.DeviceName
		} else if isTrusted {
			dp.DeviceName = tp.peer.DeviceName
		}
	}
	if _, exists := s.discovered[dp.DeviceID]; !exists && len(s.discovered) >= discoveryMaxPeers {
		cutoff := now.Add(-discoveryPeerTTL).UnixMilli()
		for id, cur := range s.discovered {
			if cur.LastSeen < cutoff {
				delete(s.discovered, id)
			}
		}
		if len(s.discovered) >= discoveryMaxPeers {
			var oldestID string
			var oldestSeen int64
			for id, cur := range s.discovered {
				if oldestID == "" || cur.LastSeen < oldestSeen {
					oldestID, oldestSeen = id, cur.LastSeen
				}
			}
			if oldestID != "" {
				delete(s.discovered, oldestID)
			}
		}
	}
	s.discovered[dp.DeviceID] = dp
	if pkt.Type == "probe" {
		if prev, ok := s.lastProbe[fromIP]; !ok || now.Sub(prev) >= discoveryProbeCooldown {
			if len(s.lastProbe) >= discoveryMaxPeers {
				for ip, ts := range s.lastProbe {
					if now.Sub(ts) >= discoveryProbeCooldown {
						delete(s.lastProbe, ip)
					}
				}
			}
			s.lastProbe[fromIP] = now
			allowProbeReply = true
		}
	}
	s.mu.Unlock()

	if onDiscovered != nil {
		onDiscovered(dp)
	}
	if allowProbeReply {
		if reply, ok := s.buildDiscoveryPacket("announce"); ok {
			_, _ = conn.WriteToUDP(reply, from)
		}
	} else if pkt.Type == "announce" && isTrusted {
		go s.verifyAndCatchUpPeer(dp.DeviceID, peerAddr)
	}
}

func (s *Service) CatchUpAllPeers() {
	for _, peer := range s.TrustedPeers() {
		if peer.Addr != "" {
			go s.verifyAndCatchUpPeer(peer.DeviceID, peer.Addr)
		}
	}
}

func (s *Service) CatchUpPeer(deviceID string) {
	s.mu.RLock()
	e, ok := s.peers[deviceID]
	running := s.running
	s.mu.RUnlock()
	if !running || !ok || e.peer.Addr == "" {
		return
	}
	go s.verifyAndCatchUpPeer(deviceID, e.peer.Addr)
}

func (s *Service) verifyAndCatchUpPeer(deviceID, candidateAddr string) {
	s.mu.Lock()
	e, ok := s.peers[deviceID]
	if !ok || s.catchingUp[deviceID] {
		s.mu.Unlock()
		return
	}
	s.catchingUp[deviceID] = true
	onPeerSeen, onCatchUp := s.cfg.OnPeerSeen, s.cfg.OnCatchUpReceive
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.catchingUp, deviceID); s.mu.Unlock() }()

	probePeer := e.peer
	if candidateAddr != "" {
		probePeer.Addr = NormalizePeerAddr(candidateAddr, DefaultPort)
	}
	if probePeer.Addr == "" {
		return
	}
	pingRes, err := s.PingPeer(probePeer)
	if err != nil || pingRes.DeviceID != deviceID {
		return
	}
	nowMs := s.nowFn().UnixMilli()
	s.mu.Lock()
	if cur, exists := s.peers[deviceID]; exists {
		cur.peer.Addr, cur.peer.LastSeen = probePeer.Addr, nowMs
		if pingRes.DeviceName != "" {
			cur.peer.DeviceName = pingRes.DeviceName
		}
		s.peers[deviceID], probePeer = cur, cur.peer
	}
	s.mu.Unlock()

	if onPeerSeen != nil {
		onPeerSeen(deviceID, probePeer.Addr, nowMs)
	}
	if pingRes.LatestSeq <= probePeer.LastSeq {
		return
	}
	cursor := probePeer.LastSeq
	for range discoveryMaxCatchUpPage {
		if cursor >= pingRes.LatestSeq {
			break
		}
		items, err := s.FetchSince(probePeer, cursor, discoveryCatchUpLimit)
		if err != nil || len(items) == 0 {
			break
		}
		nextCursor := cursor
		for _, it := range items {
			if it.Seq > nextCursor {
				nextCursor = it.Seq
			}
			if onCatchUp != nil {
				onCatchUp(it)
			}
		}
		if nextCursor <= cursor {
			break
		}
		cursor = nextCursor
		s.mu.Lock()
		if cur, exists := s.peers[deviceID]; exists && cursor > cur.peer.LastSeq {
			cur.peer.LastSeq = cursor
			s.peers[deviceID] = cur
		}
		s.mu.Unlock()
	}
}
