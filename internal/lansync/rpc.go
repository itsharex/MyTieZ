package lansync

import (
	"bytes"
	"context"
	"crypto/cipher"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
)

type sinceReq struct {
	After int64 `json:"after"`
	Limit int   `json:"limit"`
}

func (s *Service) peerAEAD(peer TrustedPeer) (cipher.AEAD, error) {
	s.mu.RLock()
	if e, ok := s.peers[peer.DeviceID]; ok && e.peer.KeyBase64 == peer.KeyBase64 && e.aead != nil {
		s.mu.RUnlock()
		return e.aead, nil
	}
	s.mu.RUnlock()
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(peer.KeyBase64))
	if err != nil {
		return nil, ErrUnauthorized
	}
	aead, err := newAEAD(key)
	if err != nil {
		return nil, ErrUnauthorized
	}
	return aead, nil
}

func (s *Service) doEncrypted(timeout time.Duration, peer TrustedPeer, path, purpose string, plainReq []byte) ([]byte, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return s.doEncryptedContext(ctx, peer, path, purpose, plainReq)
}

func (s *Service) doEncryptedContext(ctx context.Context, peer TrustedPeer, path, purpose string, plainReq []byte) ([]byte, int, error) {
	target := NormalizePeerAddr(peer.Addr, DefaultPort)
	if target == "" {
		return nil, 0, errors.New("empty peer address")
	}
	aead, err := s.peerAEAD(peer)
	if err != nil {
		return nil, 0, err
	}
	s.mu.RLock()
	selfID := s.cfg.DeviceID
	s.mu.RUnlock()

	hdr := make(http.Header, 5)
	ct, reqNonceB64, err := sealEnvelope(hdr, aead, selfID, purpose+"|"+selfID, plainReq, s.nowFn().UnixMilli())
	if err != nil {
		return nil, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+target+path, bytes.NewReader(ct))
	if err != nil {
		return nil, 0, err
	}
	req.Header = hdr

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, resp.StatusCode, ErrUnauthorized
	}
	if resp.StatusCode == http.StatusNoContent || ((purpose == "push" || purpose == "event") && resp.StatusCode == http.StatusOK) {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil, resp.StatusCode, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode, fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	respCT, err := io.ReadAll(io.LimitReader(resp.Body, maxPayloadBytes+1024))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	plain, _, err := openEnvelope(resp.Header, respCT, aead, purpose+"-resp|"+peer.DeviceID+"|"+reqNonceB64, s.nowFn())
	return plain, resp.StatusCode, err
}

func (s *Service) sendAsync(fn func()) {
	go func() {
		s.sendSem <- struct{}{}
		defer func() { <-s.sendSem }()
		fn()
	}()
}

func (s *Service) Push(p Payload) error {
	return s.PushExcept(p, "")
}

func (s *Service) PushExcept(p Payload, excludeDeviceID string) error {
	s.mu.RLock()
	running, cfg := s.running, s.cfg
	targets := make([]TrustedPeer, 0, len(s.peers))
	for _, e := range s.peers {
		if e.peer.Addr != "" && (excludeDeviceID == "" || e.peer.DeviceID != excludeDeviceID) {
			targets = append(targets, e.peer)
		}
	}
	s.mu.RUnlock()
	if !running || len(targets) == 0 {
		return nil
	}
	if p.OriginDeviceID == "" {
		p.OriginDeviceID = cfg.DeviceID
	}
	if p.OriginName == "" {
		p.OriginName = cfg.DeviceName
	}
	if p.CreatedAt == 0 {
		p.CreatedAt = s.nowFn().UnixMilli()
	}
	plainFrame, err := encodePayloadBinary(p)
	if err != nil {
		return err
	}
	for _, peer := range targets {
		tp := peer
		s.sendAsync(func() {
			if _, _, err := s.doEncrypted(transferTimeout, tp, "/sync/push", "push", plainFrame); err != nil {
				log.Printf("lan sync push to %s (%s): %v", tp.DeviceID, tp.Addr, err)
			}
		})
	}
	return nil
}

func (s *Service) PushEvent(ev ItemEvent) error {
	s.mu.RLock()
	running, cfg := s.running, s.cfg
	targets := make([]TrustedPeer, 0, len(s.peers))
	for _, e := range s.peers {
		if e.peer.Addr != "" {
			targets = append(targets, e.peer)
		}
	}
	s.mu.RUnlock()
	if !running || len(targets) == 0 || len(ev.Hashes) == 0 {
		return nil
	}
	if ev.OriginDeviceID == "" {
		ev.OriginDeviceID = cfg.DeviceID
	}
	raw, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	if len(raw) > maxPayloadBytes {
		return ErrPayloadTooLarge
	}
	for _, peer := range targets {
		tp := peer
		s.sendAsync(func() {
			if _, _, err := s.doEncrypted(controlTimeout, tp, "/sync/event", "event", raw); err != nil {
				log.Printf("lan sync event %s to %s (%s): %v", ev.Action, tp.DeviceID, tp.Addr, err)
			}
		})
	}
	return nil
}

func (s *Service) PingPeer(peer TrustedPeer) (PingResponse, error) {
	ctx, cancel := context.WithTimeout(context.Background(), controlTimeout)
	defer cancel()
	return s.PingPeerContext(ctx, peer)
}

func (s *Service) PingPeerContext(ctx context.Context, peer TrustedPeer) (PingResponse, error) {
	plain, _, err := s.doEncryptedContext(ctx, peer, "/sync/ping", "ping", nil)
	if err != nil {
		return PingResponse{}, err
	}
	var out PingResponse
	return out, json.Unmarshal(plain, &out)
}

func (s *Service) FetchSince(peer TrustedPeer, afterSeq int64, limit int) ([]Payload, error) {
	if limit <= 0 {
		limit = discoveryCatchUpLimit
	}
	reqBody, err := json.Marshal(sinceReq{After: afterSeq, Limit: limit})
	if err != nil {
		return nil, err
	}
	plain, status, err := s.doEncrypted(transferTimeout, peer, "/sync/since", "since", reqBody)
	if err != nil || status == http.StatusNoContent {
		return nil, err
	}
	return decodePayloadBatchBinary(plain)
}

func (s *Service) readEncryptedReq(w http.ResponseWriter, r *http.Request, purpose string) (peerEntry, Config, string, []byte, bool) {
	if !allowMethod(w, r, http.MethodPost) {
		return peerEntry{}, Config{}, "", nil, false
	}
	senderID := strings.TrimSpace(r.Header.Get(headerDeviceID))
	s.mu.RLock()
	cfg := s.cfg
	e, ok := s.peers[senderID]
	s.mu.RUnlock()
	if senderID == "" || !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return peerEntry{}, Config{}, "", nil, false
	}
	ct, err := io.ReadAll(io.LimitReader(r.Body, maxPayloadBytes+1024))
	if err != nil || len(ct) == 0 {
		http.Error(w, "invalid payload", http.StatusBadRequest)
		return peerEntry{}, Config{}, "", nil, false
	}
	now := s.nowFn()
	plain, nonceB64, err := openEnvelope(r.Header, ct, e.aead, purpose+"|"+senderID, now)
	if err != nil || !s.checkAndMarkNonce(senderID, nonceB64, now) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return peerEntry{}, Config{}, "", nil, false
	}
	updated, changed := s.UpdatePeerProgress(senderID, "", "", now.UnixMilli(), 0)
	if cfg.OnPeerSeen != nil && updated.DeviceID != "" {
		cfg.OnPeerSeen(updated, changed)
	}
	return e, cfg, nonceB64, plain, true
}

func (s *Service) handlePing(w http.ResponseWriter, r *http.Request) {
	e, cfg, reqNonce, _, ok := s.readEncryptedReq(w, r, "ping")
	if !ok {
		return
	}
	var latestSeq int64
	if cfg.OnLatestSeq != nil {
		latestSeq = cfg.OnLatestSeq()
	}
	plain, _ := json.Marshal(PingResponse{DeviceID: cfg.DeviceID, DeviceName: cfg.DeviceName, Protocol: protocolVersion, LatestSeq: latestSeq})
	ct, _, err := sealEnvelope(w.Header(), e.aead, "", "ping-resp|"+cfg.DeviceID+"|"+reqNonce, plain, s.nowFn().UnixMilli())
	if err != nil {
		http.Error(w, "encrypt error", http.StatusInternalServerError)
		return
	}
	_, _ = w.Write(ct)
}

func (s *Service) handlePush(w http.ResponseWriter, r *http.Request) {
	e, cfg, _, plain, ok := s.readEncryptedReq(w, r, "push")
	if !ok {
		return
	}
	p, err := decodePayloadBinary(plain)
	if err != nil {
		http.Error(w, "invalid payload", http.StatusBadRequest)
		return
	}
	if p.OriginDeviceID == "" || p.OriginDeviceID == cfg.DeviceID || p.OriginDeviceID != e.peer.DeviceID {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if cfg.OnReceive != nil {
		cfg.OnReceive(p)
	}
	w.WriteHeader(http.StatusOK)
}

func (s *Service) handleEvent(w http.ResponseWriter, r *http.Request) {
	e, cfg, _, plain, ok := s.readEncryptedReq(w, r, "event")
	if !ok {
		return
	}
	var ev ItemEvent
	if err := json.Unmarshal(plain, &ev); err != nil || ev.Action == "" || len(ev.Hashes) == 0 {
		http.Error(w, "invalid event", http.StatusBadRequest)
		return
	}
	if ev.OriginDeviceID == "" || ev.OriginDeviceID == cfg.DeviceID || ev.OriginDeviceID != e.peer.DeviceID {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if cfg.OnItemEvent != nil {
		cfg.OnItemEvent(ev)
	}
	w.WriteHeader(http.StatusOK)
}

func (s *Service) handleSince(w http.ResponseWriter, r *http.Request) {
	e, cfg, reqNonce, plain, ok := s.readEncryptedReq(w, r, "since")
	if !ok {
		return
	}
	if cfg.OnListSince == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var req sinceReq
	if len(plain) > 0 {
		if err := json.Unmarshal(plain, &req); err != nil {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
	}
	limit := req.Limit
	if limit <= 0 {
		limit = discoveryCatchUpLimit
	}
	items := cfg.OnListSince(req.After, min(limit, 100))
	if len(items) == 0 {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	for i := range items {
		if items[i].OriginDeviceID == "" {
			items[i].OriginDeviceID = cfg.DeviceID
		}
		if items[i].OriginName == "" {
			items[i].OriginName = cfg.DeviceName
		}
	}
	plainBatch, err := encodePayloadBatchBinary(items)
	if err != nil {
		http.Error(w, "encode error", http.StatusInternalServerError)
		return
	}
	ct, _, err := sealEnvelope(w.Header(), e.aead, "", "since-resp|"+cfg.DeviceID+"|"+reqNonce, plainBatch, s.nowFn().UnixMilli())
	if err != nil {
		http.Error(w, "encrypt error", http.StatusInternalServerError)
		return
	}
	_, _ = w.Write(ct)
}
