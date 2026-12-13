package lansync

import (
	"context"
	"crypto/cipher"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"mytiez/internal/store"
)

const (
	DefaultPort             = 19847
	DefaultDiscoveryPort    = 19848
	protocolVersion         = "mytiez-lan-v2"
	maxPayloadBytes         = 16 << 20
	controlTimeout          = 4 * time.Second
	transferTimeout         = 15 * time.Second
	snapshotTimeout         = 2 * time.Minute
	discoveryMaxPacketBytes = 1024
	discoveryCatchUpLimit   = 20
	discoveryMaxCatchUpPage = 25
	discoveryPeerTTL         = 5 * time.Minute
	discoveryMaxPeers        = 64
	discoveryProbeCooldown   = 200 * time.Millisecond
	discoveryProbeRetryDelay = 350 * time.Millisecond
	maxConcurrentSends       = 8
)

type TrustedPeer struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	Addr       string `json:"addr"`
	KeyBase64  string `json:"key_base64"`
	LastSeen   int64  `json:"last_seen,omitempty"`
	LastSeq    int64  `json:"last_seq,omitempty"`
}

type DiscoveredPeer struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	Addr       string `json:"addr"`
	Pairing    bool   `json:"pairing"`
	LastSeen   int64  `json:"last_seen"`
}

type Payload struct {
	Seq            int64  `json:"seq,omitempty"`
	OriginDeviceID string `json:"origin_device_id"`
	OriginName     string `json:"origin_name"`
	Kind           string `json:"kind"`
	Content        string `json:"content,omitempty"`
	HTMLContent    string `json:"html_content,omitempty"`
	ImageBytes     []byte `json:"-"`
	CreatedAt      int64  `json:"created_at"`
}

type HistorySnapshot struct {
	OriginDeviceID string
	OriginName     string
	ZipPath        string
	ByteSize       int64
	ReceivedAt     int64
}

type ItemEvent struct {
	OriginDeviceID string   `json:"origin_device_id"`
	Action         string   `json:"action"` // "pin", "tags", "edit", "delete"
	Kind           string   `json:"kind"`
	Hashes         []string `json:"hashes"`
	Pinned         bool     `json:"pinned,omitempty"`
	Tags           []string `json:"tags,omitempty"`
	Text           string   `json:"text,omitempty"`
}

type HealthResponse struct {
	Protocol string `json:"protocol"`
	Pairing  bool   `json:"pairing"`
}

type PingResponse struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	Protocol   string `json:"protocol"`
	LatestSeq  int64  `json:"latest_seq"`
}

type pairMsg struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	PubKey     []byte `json:"pub_key"`
	Nonce      []byte `json:"nonce"`
	Proof      []byte `json:"proof"`
	ListenPort int    `json:"listen_port,omitempty"`
}

type discoveryPacket struct {
	Type       string `json:"type"`
	Protocol   string `json:"protocol"`
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	Port       int    `json:"port"`
	Pairing    bool   `json:"pairing"`
}

type peerEntry struct {
	peer TrustedPeer
	aead cipher.AEAD
}

type Config struct {
	Port              int
	DiscoveryPort     int
	DiscoveryBindAddr string
	DiscoveryTargets  []string
	DeviceID          string
	DeviceName        string
	TrustedPeers      []TrustedPeer
	OnReceive         func(Payload)
	OnCatchUpReceive  func(Payload)
	OnSnapshotReceive func(HistorySnapshot)
	OnItemEvent       func(ItemEvent)
	OnPaired          func(TrustedPeer)
	OnPeerSeen        func(peer TrustedPeer, changed bool)
	OnDiscovered      func(DiscoveredPeer)
	OnListSince       func(afterSeq int64, limit int) []Payload
	OnLatestSeq       func() int64
}

type Service struct {
	mu          sync.RWMutex
	cfg         Config
	peers       map[string]peerEntry
	discovered  map[string]DiscoveredPeer
	lastProbe   map[string]time.Time
	catchingUp  map[string]bool
	nonces      map[string]time.Time
	pairCode    string
	pairExpires time.Time
	pairFails   int
	ln              net.Listener
	srv             *http.Server
	udpConn         *net.UDPConn
	probeRetryTimer *time.Timer
	client          *http.Client
	sendSem     chan struct{}
	running     bool
	nowFn       func() time.Time
}

func newLANHTTPClient() *http.Client {
	dialer := &net.Dialer{Timeout: controlTimeout, KeepAlive: 30 * time.Second}
	tr := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil {
				if !IsPrivateOrLocalIP(ip) && !ip.IsUnspecified() {
					return nil, errors.New("refusing non-LAN peer address")
				}
				return dialer.DialContext(ctx, network, addr)
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			for _, ipAddr := range ips {
				if IsPrivateOrLocalIP(ipAddr.IP) {
					return dialer.DialContext(ctx, network, net.JoinHostPort(ipAddr.IP.String(), port))
				}
			}
			return nil, errors.New("refusing non-LAN peer address")
		},
		MaxIdleConns:        16,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     60 * time.Second,
	}
	return &http.Client{
		Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func NewService(cfg Config) *Service {
	s := &Service{
		cfg:        normalizeConfig(cfg),
		peers:      make(map[string]peerEntry),
		discovered: make(map[string]DiscoveredPeer),
		lastProbe:  make(map[string]time.Time),
		catchingUp: make(map[string]bool),
		nonces:     make(map[string]time.Time),
		client:     newLANHTTPClient(),
		sendSem:    make(chan struct{}, maxConcurrentSends),
		nowFn:      time.Now,
	}
	s.applyTrustedPeersLocked(cfg.TrustedPeers)
	return s
}

func normalizeConfig(cfg Config) Config {
	cfg.DeviceName = store.TrimLanDisplayName(cfg.DeviceName)
	if cfg.DeviceName == "" {
		cfg.DeviceName = DefaultDeviceName()
	}
	if strings.TrimSpace(cfg.DeviceID) == "" {
		cfg.DeviceID = cfg.DeviceName
	}
	return cfg
}

func makePeerEntry(p TrustedPeer) (peerEntry, bool) {
	p.DeviceID = strings.TrimSpace(p.DeviceID)
	p.DeviceName = store.TrimLanDisplayName(p.DeviceName)
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(p.KeyBase64))
	if p.DeviceID == "" || err != nil {
		return peerEntry{}, false
	}
	aead, err := newAEAD(key)
	if err != nil {
		return peerEntry{}, false
	}
	p.Addr = NormalizePeerAddr(p.Addr, DefaultPort)
	return peerEntry{peer: p, aead: aead}, true
}

func (s *Service) applyTrustedPeersLocked(peers []TrustedPeer) {
	next := make(map[string]peerEntry, len(peers))
	for _, p := range peers {
		e, ok := makePeerEntry(p)
		if !ok || e.peer.DeviceID == s.cfg.DeviceID {
			continue
		}
		if old, exists := s.peers[e.peer.DeviceID]; exists && old.peer.KeyBase64 == e.peer.KeyBase64 {
			if e.peer.DeviceName == "" {
				e.peer.DeviceName = old.peer.DeviceName
			}
			if e.peer.Addr == "" || (old.peer.Addr != "" && old.peer.LastSeen > e.peer.LastSeen) {
				e.peer.Addr = old.peer.Addr
			}
			e.peer.LastSeen = max(e.peer.LastSeen, old.peer.LastSeen)
			e.peer.LastSeq = max(e.peer.LastSeq, old.peer.LastSeq)
			if old.aead != nil {
				e.aead = old.aead
			}
		}
		next[e.peer.DeviceID] = e
	}
	s.peers = next
}

func (s *Service) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		return nil
	}
	port := s.cfg.Port
	if port < 0 {
		port = DefaultPort
	}
	ln, err := net.Listen("tcp", fmt.Sprintf("0.0.0.0:%d", port))
	if err != nil {
		return err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/health", s.handleHealth)
	mux.HandleFunc("/pair", s.handlePair)
	mux.HandleFunc("/sync/ping", s.handlePing)
	mux.HandleFunc("/sync/push", s.handlePush)
	mux.HandleFunc("/sync/event", s.handleEvent)
	mux.HandleFunc("/sync/since", s.handleSince)
	mux.HandleFunc("/sync/snapshot", s.handleSnapshot)
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: 60 * time.Second}
	s.ln, s.srv, s.running = ln, srv, true
	s.startDiscoveryLocked()
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("lan sync server stopped unexpectedly: %v", err)
			s.mu.Lock()
			if s.srv == srv {
				s.srv, s.ln, s.running, s.pairCode = nil, nil, false, ""
				s.stopDiscoveryLocked()
			}
			s.mu.Unlock()
		}
	}()
	go func() {
		s.AnnounceOnline()
		s.TriggerDiscovery()
		s.CatchUpAllPeers()
	}()
	return nil
}

func (s *Service) Stop() {
	s.mu.Lock()
	srv := s.srv
	s.srv, s.ln, s.running, s.pairCode = nil, nil, false, ""
	s.stopDiscoveryLocked()
	s.mu.Unlock()
	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}
	if s.client != nil {
		s.client.CloseIdleConnections()
	}
}

func (s *Service) Running() bool               { s.mu.RLock(); defer s.mu.RUnlock(); return s.running }
func (s *Service) RemoveTrustedPeer(id string) { s.mu.Lock(); delete(s.peers, id); s.mu.Unlock() }

func (s *Service) Addr() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.ln == nil {
		return ""
	}
	return s.ln.Addr().String()
}

func (s *Service) ListenPort() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.ln != nil {
		if ta, ok := s.ln.Addr().(*net.TCPAddr); ok {
			return ta.Port
		}
	}
	if s.cfg.Port > 0 {
		return s.cfg.Port
	}
	return DefaultPort
}

func (s *Service) UpdateConfig(cfg Config) error {
	cfg = normalizeConfig(cfg)
	s.mu.Lock()
	wasRunning := s.running
	portChanged := s.cfg.Port != cfg.Port
	nameChanged := s.cfg.DeviceName != cfg.DeviceName
	discChanged := s.cfg.DiscoveryPort != cfg.DiscoveryPort || strings.TrimSpace(s.cfg.DiscoveryBindAddr) != strings.TrimSpace(cfg.DiscoveryBindAddr)
	s.cfg = cfg
	s.applyTrustedPeersLocked(cfg.TrustedPeers)
	if wasRunning && !portChanged && discChanged {
		s.stopDiscoveryLocked()
		s.startDiscoveryLocked()
	}
	s.mu.Unlock()
	if wasRunning && portChanged {
		s.Stop()
		return s.Start()
	}
	if wasRunning && nameChanged {
		go s.AnnounceOnline()
	}
	return nil
}

func (s *Service) UpsertTrustedPeer(peer TrustedPeer) {
	e, ok := makePeerEntry(peer)
	if !ok {
		return
	}
	s.mu.Lock()
	if e.peer.DeviceID != s.cfg.DeviceID {
		if old, exists := s.peers[e.peer.DeviceID]; exists {
			if e.peer.DeviceName == "" {
				e.peer.DeviceName = old.peer.DeviceName
			}
			if e.peer.Addr == "" {
				e.peer.Addr = old.peer.Addr
			}
			e.peer.LastSeen = max(e.peer.LastSeen, old.peer.LastSeen)
			e.peer.LastSeq = max(e.peer.LastSeq, old.peer.LastSeq)
		}
		s.peers[e.peer.DeviceID] = e
	}
	s.mu.Unlock()
}

func (s *Service) TrustedPeers() []TrustedPeer {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]TrustedPeer, 0, len(s.peers))
	for _, e := range s.peers {
		out = append(out, e.peer)
	}
	return out
}

func (s *Service) Peer(deviceID string) (TrustedPeer, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	e, ok := s.peers[deviceID]
	if !ok {
		return TrustedPeer{}, false
	}
	return e.peer, true
}

func (s *Service) UpdatePeerProgress(deviceID, addr, deviceName string, lastSeen, seq int64) (TrustedPeer, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.peers[deviceID]
	if !ok {
		return TrustedPeer{}, false
	}
	orig := e.peer
	if addr != "" {
		if norm := NormalizePeerAddr(addr, DefaultPort); norm != "" {
			e.peer.Addr = norm
		}
	}
	if name := store.TrimLanDisplayName(deviceName); name != "" {
		e.peer.DeviceName = name
	}
	e.peer.LastSeen = max(e.peer.LastSeen, lastSeen)
	e.peer.LastSeq = max(e.peer.LastSeq, seq)
	if e.peer == orig {
		return e.peer, false
	}
	s.peers[deviceID] = e
	return e.peer, true
}

func (s *Service) isNonceReplayed(deviceID, nonce string, now time.Time) bool {
	if deviceID == "" || nonce == "" {
		return true
	}
	key := deviceID + "|" + nonce
	s.mu.RLock()
	exp, ok := s.nonces[key]
	s.mu.RUnlock()
	return ok && now.Before(exp)
}

func (s *Service) checkAndMarkNonce(deviceID, nonce string, now time.Time) bool {
	if deviceID == "" || nonce == "" {
		return false
	}
	key := deviceID + "|" + nonce
	s.mu.Lock()
	defer s.mu.Unlock()
	if exp, ok := s.nonces[key]; ok && now.Before(exp) {
		return false
	}
	if len(s.nonces) >= nonceCacheMaxSize {
		for k, exp := range s.nonces {
			if !now.Before(exp) {
				delete(s.nonces, k)
			}
		}
		if len(s.nonces) >= nonceCacheMaxSize {
			return false
		}
	}
	s.nonces[key] = now.Add(nonceCacheTTL)
	return true
}

func allowMethod(w http.ResponseWriter, r *http.Request, method string) bool {
	if !isRemoteAddrAllowed(r.RemoteAddr) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return false
	}
	if r.Method != method {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return false
	}
	return true
}
