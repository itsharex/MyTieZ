package lansync

import (
	"bytes"
	"context"
	"crypto/hmac"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"mytiez/internal/store"
)

func (s *Service) StopPairing() {
	s.mu.Lock()
	wasPairing := s.pairCode != ""
	running := s.running
	s.pairCode = ""
	s.mu.Unlock()
	if wasPairing && running {
		go s.AnnounceOnline()
	}
}

func (s *Service) StartPairing(ttl time.Duration) (string, time.Time, error) {
	if ttl <= 0 {
		ttl = DefaultPairingTTL
	}
	code, err := generatePairingCode()
	if err != nil {
		return "", time.Time{}, err
	}
	exp := s.nowFn().Add(ttl)
	s.mu.Lock()
	s.pairCode, s.pairExpires, s.pairFails = code, exp, 0
	running := s.running
	s.mu.Unlock()
	if running {
		go s.AnnounceOnline()
	}
	return code, exp, nil
}

func (s *Service) PairingStatus() (string, time.Time, bool) {
	now := s.nowFn()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pairCode == "" || !now.Before(s.pairExpires) {
		s.pairCode = ""
		return "", time.Time{}, false
	}
	return s.pairCode, s.pairExpires, true
}

func (s *Service) PairWithPeer(peerAddr, code string) (TrustedPeer, error) {
	target, code := NormalizePeerAddr(peerAddr, DefaultPort), strings.TrimSpace(code)
	if target == "" {
		return TrustedPeer{}, errors.New("empty peer address")
	}
	if len(code) != 6 {
		return TrustedPeer{}, ErrInvalidCode
	}
	cPriv, err := newX25519Key()
	cNonce, err2 := randomBytes(16)
	if err != nil || err2 != nil {
		return TrustedPeer{}, errors.New("crypto error")
	}
	cPub := cPriv.PublicKey().Bytes()
	s.mu.RLock()
	selfID, selfName := s.cfg.DeviceID, s.cfg.DeviceName
	s.mu.RUnlock()

	body, _ := json.Marshal(pairMsg{
		DeviceID: selfID, DeviceName: selfName, ListenPort: s.ListenPort(),
		PubKey: cPub, Nonce: cNonce, Proof: computePairProof(code, "pair-req", cPub, selfID, cNonce),
	})
	ctx, cancel := context.WithTimeout(context.Background(), controlTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+target+"/pair", bytes.NewReader(body))
	if err != nil {
		return TrustedPeer{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return TrustedPeer{}, err
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusForbidden:
		return TrustedPeer{}, ErrPairingClosed
	case http.StatusUnauthorized:
		return TrustedPeer{}, ErrInvalidCode
	default:
		return TrustedPeer{}, fmt.Errorf("pair failed with status %d", resp.StatusCode)
	}
	var pr pairMsg
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8192)).Decode(&pr); err != nil || pr.DeviceID == "" || pr.DeviceID == selfID || len(pr.Nonce) < 16 {
		return TrustedPeer{}, errors.New("invalid pair response")
	}
	if !hmac.Equal(pr.Proof, computePairProof(code, "pair-resp", pr.PubKey, pr.DeviceID, pr.Nonce, cNonce)) {
		return TrustedPeer{}, ErrInvalidCode
	}
	key, err := derivePairKey(cPriv, pr.PubKey, cNonce, pr.Nonce, code)
	if err != nil {
		return TrustedPeer{}, err
	}
	peer := TrustedPeer{DeviceID: pr.DeviceID, DeviceName: store.TrimLanDisplayName(pr.DeviceName), Addr: target, KeyBase64: base64.StdEncoding.EncodeToString(key), LastSeen: s.nowFn().UnixMilli()}
	s.UpsertTrustedPeer(peer)
	return peer, nil
}

func (s *Service) handleHealth(w http.ResponseWriter, r *http.Request) {
	if !allowMethod(w, r, http.MethodGet) {
		return
	}
	_, _, pairing := s.PairingStatus()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(HealthResponse{Protocol: protocolVersion, Pairing: pairing})
}

func (s *Service) handlePair(w http.ResponseWriter, r *http.Request) {
	if !allowMethod(w, r, http.MethodPost) {
		return
	}
	var req pairMsg
	if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&req); err != nil || len(req.Nonce) < 16 || len(req.PubKey) == 0 {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	now := s.nowFn()
	s.mu.Lock()
	if s.pairCode == "" || !now.Before(s.pairExpires) {
		s.pairCode = ""
		s.mu.Unlock()
		http.Error(w, "pairing closed", http.StatusForbidden)
		return
	}
	selfID, selfName, onPaired, code, running := s.cfg.DeviceID, s.cfg.DeviceName, s.cfg.OnPaired, s.pairCode, s.running
	if req.DeviceID == "" || req.DeviceID == selfID {
		s.mu.Unlock()
		http.Error(w, "invalid device id", http.StatusBadRequest)
		return
	}
	if !hmac.Equal(req.Proof, computePairProof(code, "pair-req", req.PubKey, req.DeviceID, req.Nonce)) {
		s.pairFails++
		closed := false
		if s.pairFails >= maxPairingFailures {
			s.pairCode = ""
			closed = true
		}
		s.mu.Unlock()
		if closed && running {
			go s.AnnounceOnline()
		}
		http.Error(w, "invalid pairing code", http.StatusUnauthorized)
		return
	}
	s.pairCode = ""
	s.mu.Unlock()
	if running {
		go s.AnnounceOnline()
	}

	hPriv, err := newX25519Key()
	hNonce, err2 := randomBytes(16)
	if err != nil || err2 != nil {
		http.Error(w, "key error", http.StatusInternalServerError)
		return
	}
	key, err := derivePairKey(hPriv, req.PubKey, req.Nonce, hNonce, code)
	if err != nil {
		http.Error(w, "ecdh error", http.StatusBadRequest)
		return
	}
	remoteHost, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		remoteHost = r.RemoteAddr
	}
	peerPort := req.ListenPort
	if peerPort <= 0 || peerPort > 65535 {
		peerPort = DefaultPort
	}
	peer := TrustedPeer{
		DeviceID: req.DeviceID, DeviceName: store.TrimLanDisplayName(req.DeviceName),
		Addr:      net.JoinHostPort(strings.Trim(remoteHost, "[]"), strconv.Itoa(peerPort)),
		KeyBase64: base64.StdEncoding.EncodeToString(key), LastSeen: now.UnixMilli(),
	}
	s.UpsertTrustedPeer(peer)
	if onPaired != nil {
		onPaired(peer)
	}
	hPub := hPriv.PublicKey().Bytes()
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(pairMsg{
		DeviceID: selfID, DeviceName: selfName, PubKey: hPub, Nonce: hNonce,
		Proof: computePairProof(code, "pair-resp", hPub, selfID, hNonce, req.Nonce),
	}); err != nil {
		log.Printf("lan sync write pair response to %s: %v", req.DeviceID, err)
	}
}
