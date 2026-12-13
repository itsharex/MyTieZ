package lansync

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

func (s *Service) SendSnapshot(peer TrustedPeer, zipPath string) error {
	target := NormalizePeerAddr(peer.Addr, DefaultPort)
	if target == "" {
		return errors.New("empty peer address")
	}
	info, err := os.Stat(zipPath)
	if err != nil {
		return err
	}
	if info.Size() > maxSnapshotBytes {
		return ErrSnapshotTooLarge
	}
	f, err := os.Open(zipPath)
	if err != nil {
		return err
	}
	aead, err := s.peerAEAD(peer)
	if err != nil {
		_ = f.Close()
		return err
	}
	s.mu.RLock()
	selfID := s.cfg.DeviceID
	s.mu.RUnlock()

	hdr := make(http.Header, 5)
	baseNonce, ts, nonceB64, err := prepareEnvelopeHeaders(hdr, selfID, s.nowFn().UnixMilli())
	if err != nil {
		_ = f.Close()
		return err
	}
	aadBase := "snapshot|" + selfID + "|" + ts + "|" + nonceB64
	pr, pw := io.Pipe()
	go func() {
		defer f.Close()
		pw.CloseWithError(writeEncryptedStream(pw, f, aead, aadBase, baseNonce, maxSnapshotBytes))
	}()

	ctx, cancel := context.WithTimeout(context.Background(), snapshotTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+target+"/sync/snapshot", pr)
	if err != nil {
		_ = pr.Close()
		return err
	}
	req.Header = hdr
	resp, err := s.client.Do(req)
	_ = pr.Close()
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	switch resp.StatusCode {
	case http.StatusOK, http.StatusNoContent:
		return nil
	case http.StatusUnauthorized:
		return ErrUnauthorized
	case http.StatusRequestEntityTooLarge:
		return ErrSnapshotTooLarge
	default:
		return fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
}

func (s *Service) handleSnapshot(w http.ResponseWriter, r *http.Request) {
	if !allowMethod(w, r, http.MethodPost) {
		return
	}
	senderID := strings.TrimSpace(r.Header.Get(headerDeviceID))
	s.mu.RLock()
	cfg := s.cfg
	e, ok := s.peers[senderID]
	s.mu.RUnlock()
	if senderID == "" || !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	now := s.nowFn()
	baseNonce, ts, nonceB64, err := parseEnvelopeHeaders(r.Header, now)
	if err != nil || s.isNonceReplayed(senderID, nonceB64, now) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if cfg.OnSnapshotReceive == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(snapshotTimeout))
	_ = rc.SetWriteDeadline(time.Now().Add(snapshotTimeout + 10*time.Second))

	var tmp *os.File
	var tmpPath string
	openWriter := func() (io.Writer, error) {
		if !s.checkAndMarkNonce(senderID, nonceB64, now) {
			return nil, ErrUnauthorized
		}
		f, err := os.CreateTemp("", "mytiez-lan-snap-*.zip")
		if err != nil {
			return nil, err
		}
		tmp = f
		tmpPath = f.Name()
		return f, nil
	}

	aadBase := "snapshot|" + senderID + "|" + ts + "|" + nonceB64
	n, err := decryptEncryptedStream(openWriter, r.Body, e.aead, aadBase, baseNonce, maxSnapshotBytes)
	var closeErr error
	if tmp != nil {
		closeErr = tmp.Close()
	}
	if err != nil || closeErr != nil {
		if tmpPath != "" {
			_ = os.Remove(tmpPath)
		}
		switch {
		case errors.Is(err, ErrSnapshotTooLarge):
			http.Error(w, "snapshot too large", http.StatusRequestEntityTooLarge)
		case errors.Is(err, ErrUnauthorized):
			http.Error(w, "unauthorized", http.StatusUnauthorized)
		default:
			http.Error(w, "snapshot error", http.StatusInternalServerError)
		}
		return
	}
	updated, changed := s.UpdatePeerProgress(senderID, "", "", now.UnixMilli(), 0)
	if cfg.OnPeerSeen != nil && updated.DeviceID != "" {
		cfg.OnPeerSeen(updated, changed)
	}
	cfg.OnSnapshotReceive(HistorySnapshot{
		OriginDeviceID: senderID,
		OriginName:     e.peer.DeviceName,
		ZipPath:        tmpPath,
		ByteSize:       n,
		ReceivedAt:     now.UnixMilli(),
	})
	w.WriteHeader(http.StatusOK)
}
