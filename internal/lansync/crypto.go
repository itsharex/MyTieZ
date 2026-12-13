package lansync

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultPairingTTL  = 60 * time.Second
	replayWindow       = 5 * time.Minute
	nonceCacheTTL      = 10 * time.Minute
	nonceCacheMaxSize  = 4096
	maxPairingFailures = 5
	gcmNonceSize       = 12
	aes256KeySize      = 32
	snapshotChunkSize  = 256 << 10
	maxSnapshotBytes   = 256 << 20

	headerVersion   = "X-MyTieZ-Version"
	headerDeviceID  = "X-MyTieZ-Device-ID"
	headerTimestamp = "X-MyTieZ-Timestamp"
	headerNonce     = "X-MyTieZ-Nonce"
)

var (
	ErrPayloadTooLarge  = errors.New("payload exceeds 16 MiB limit")
	ErrSnapshotTooLarge = errors.New("snapshot exceeds 256 MiB limit")
	ErrUnauthorized     = errors.New("unauthorized peer")
	ErrPairingClosed    = errors.New("pairing window is closed")
	ErrInvalidCode      = errors.New("invalid pairing code")
)

// Zero-reflection single-allocation binary frame:
// [8B seq][8B createdAt][4B+originID][4B+originName][4B+kind][4B+text][4B+html][4B+image].
func encodePayloadBinary(p Payload) ([]byte, error) {
	text, html := NormalizeText(p.Content), NormalizeText(p.HTMLContent)
	total := 40 + len(p.OriginDeviceID) + len(p.OriginName) + len(p.Kind) + len(text) + len(html) + len(p.ImageBytes)
	if total > maxPayloadBytes {
		return nil, ErrPayloadTooLarge
	}
	buf := make([]byte, 0, total)
	buf = binary.BigEndian.AppendUint64(buf, uint64(p.Seq))
	buf = binary.BigEndian.AppendUint64(buf, uint64(p.CreatedAt))
	for _, s := range [...]string{p.OriginDeviceID, p.OriginName, p.Kind, text, html} {
		buf = binary.BigEndian.AppendUint32(buf, uint32(len(s)))
		buf = append(buf, s...)
	}
	buf = binary.BigEndian.AppendUint32(buf, uint32(len(p.ImageBytes)))
	return append(buf, p.ImageBytes...), nil
}

func decodePayloadBinary(raw []byte) (Payload, error) {
	if len(raw) < 16 {
		return Payload{}, errors.New("truncated frame")
	}
	p := Payload{Seq: int64(binary.BigEndian.Uint64(raw[0:8])), CreatedAt: int64(binary.BigEndian.Uint64(raw[8:16]))}
	off := 16
	readChunk := func() ([]byte, bool) {
		if off+4 > len(raw) {
			return nil, false
		}
		n := int(binary.BigEndian.Uint32(raw[off : off+4]))
		off += 4
		if n < 0 || n > len(raw)-off {
			return nil, false
		}
		b := raw[off : off+n]
		off += n
		return b, true
	}
	for _, dst := range [...]*string{&p.OriginDeviceID, &p.OriginName, &p.Kind, &p.Content, &p.HTMLContent} {
		b, ok := readChunk()
		if !ok {
			return Payload{}, errors.New("corrupt frame")
		}
		*dst = string(b)
	}
	img, ok := readChunk()
	if !ok || off != len(raw) {
		return Payload{}, errors.New("corrupt frame")
	}
	if len(img) > 0 {
		p.ImageBytes = bytes.Clone(img)
	}
	return p, nil
}

func encodePayloadBatchBinary(items []Payload) ([]byte, error) {
	out, written := make([]byte, 4), 0
	for _, it := range items {
		frame, err := encodePayloadBinary(it)
		if err != nil {
			continue
		}
		if len(out)+4+len(frame) > maxPayloadBytes {
			if written == 0 {
				continue
			}
			break
		}
		out = binary.BigEndian.AppendUint32(out, uint32(len(frame)))
		out = append(out, frame...)
		written++
	}
	binary.BigEndian.PutUint32(out[0:4], uint32(written))
	return out, nil
}

func decodePayloadBatchBinary(raw []byte) ([]Payload, error) {
	if len(raw) < 4 {
		return nil, errors.New("truncated batch")
	}
	count := int(binary.BigEndian.Uint32(raw[0:4]))
	if count < 0 || count > 1000 {
		return nil, errors.New("invalid batch count")
	}
	out := make([]Payload, 0, count)
	off := 4
	for range count {
		if off+4 > len(raw) {
			return nil, errors.New("truncated batch")
		}
		n := int(binary.BigEndian.Uint32(raw[off : off+4]))
		off += 4
		if n <= 0 || n > len(raw)-off {
			return nil, errors.New("invalid batch item")
		}
		p, err := decodePayloadBinary(raw[off : off+n])
		if err != nil {
			return nil, err
		}
		out = append(out, p)
		off += n
	}
	if off != len(raw) {
		return nil, errors.New("trailing batch bytes")
	}
	return out, nil
}

func newAEAD(key []byte) (cipher.AEAD, error) {
	if len(key) != aes256KeySize {
		return nil, errors.New("invalid AES-256 key")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func prepareEnvelopeHeaders(h http.Header, deviceID string, nowMs int64) ([]byte, string, string, error) {
	nonce, err := randomBytes(gcmNonceSize)
	if err != nil {
		return nil, "", "", err
	}
	nonceB64, ts := base64.StdEncoding.EncodeToString(nonce), strconv.FormatInt(nowMs, 10)
	h.Set("Content-Type", "application/octet-stream")
	h.Set(headerVersion, "2")
	if deviceID != "" {
		h.Set(headerDeviceID, deviceID)
	}
	h.Set(headerTimestamp, ts)
	h.Set(headerNonce, nonceB64)
	return nonce, ts, nonceB64, nil
}

func parseEnvelopeHeaders(h http.Header, now time.Time) ([]byte, string, string, error) {
	ts, nonceB64 := strings.TrimSpace(h.Get(headerTimestamp)), strings.TrimSpace(h.Get(headerNonce))
	nonce, err := base64.StdEncoding.DecodeString(nonceB64)
	if err != nil || len(nonce) != gcmNonceSize || !isTimestampWithinWindow(ts, now) {
		return nil, "", "", ErrUnauthorized
	}
	return nonce, ts, nonceB64, nil
}

func sealEnvelope(h http.Header, aead cipher.AEAD, deviceID, aadPrefix string, plain []byte, nowMs int64) ([]byte, string, error) {
	nonce, ts, nonceB64, err := prepareEnvelopeHeaders(h, deviceID, nowMs)
	if err != nil {
		return nil, "", err
	}
	return aead.Seal(nil, nonce, plain, []byte(aadPrefix+"|"+ts+"|"+nonceB64)), nonceB64, nil
}

func openEnvelope(h http.Header, ct []byte, aead cipher.AEAD, aadPrefix string, now time.Time) ([]byte, string, error) {
	nonce, ts, nonceB64, err := parseEnvelopeHeaders(h, now)
	if err != nil {
		return nil, "", err
	}
	plain, err := aead.Open(nil, nonce, ct, []byte(aadPrefix+"|"+ts+"|"+nonceB64))
	if err != nil {
		return nil, "", ErrUnauthorized
	}
	return plain, nonceB64, nil
}

func deriveChunkNonce(base []byte, idx uint64) [gcmNonceSize]byte {
	var out [gcmNonceSize]byte
	copy(out[:], base)
	var ctr [8]byte
	binary.BigEndian.PutUint64(ctr[:], idx)
	for i := range 8 {
		out[4+i] ^= ctr[i]
	}
	return out
}

func writeEncryptedStream(w io.Writer, r io.Reader, aead cipher.AEAD, aadBase string, baseNonce []byte, maxBytes int64) error {
	plainBuf := make([]byte, snapshotChunkSize)
	ctBuf := make([]byte, 0, snapshotChunkSize+aead.Overhead())
	var hdr [5]byte
	var total int64
	var idx uint64
	for {
		n, readErr := r.Read(plainBuf)
		if n > 0 {
			total += int64(n)
			if total > maxBytes {
				return ErrSnapshotTooLarge
			}
			nonce := deriveChunkNonce(baseNonce, idx)
			aad := []byte(aadBase + "|" + strconv.FormatUint(idx, 10) + "|0")
			ct := aead.Seal(ctBuf[:0], nonce[:], plainBuf[:n], aad)
			hdr[0] = 0
			binary.BigEndian.PutUint32(hdr[1:5], uint32(len(ct)))
			if _, err := w.Write(hdr[:]); err != nil {
				return err
			}
			if _, err := w.Write(ct); err != nil {
				return err
			}
			idx++
		}
		if readErr == io.EOF {
			nonce := deriveChunkNonce(baseNonce, idx)
			aad := []byte(aadBase + "|" + strconv.FormatUint(idx, 10) + "|1")
			ct := aead.Seal(ctBuf[:0], nonce[:], nil, aad)
			hdr[0] = 1
			binary.BigEndian.PutUint32(hdr[1:5], uint32(len(ct)))
			if _, err := w.Write(hdr[:]); err != nil {
				return err
			}
			_, err := w.Write(ct)
			return err
		}
		if readErr != nil {
			return readErr
		}
	}
}

func decryptEncryptedStream(openWriter func() (io.Writer, error), r io.Reader, aead cipher.AEAD, aadBase string, baseNonce []byte, maxBytes int64) (int64, error) {
	maxChunkCT := snapshotChunkSize + aead.Overhead()
	ctBuf := make([]byte, maxChunkCT)
	plainBuf := make([]byte, 0, snapshotChunkSize)
	var hdr [5]byte
	var total int64
	var idx uint64
	var w io.Writer
	for {
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			return 0, ErrUnauthorized
		}
		flag := hdr[0]
		ctLen := int(binary.BigEndian.Uint32(hdr[1:5]))
		if (flag != 0 && flag != 1) || ctLen < aead.Overhead() || ctLen > maxChunkCT {
			return 0, ErrUnauthorized
		}
		if _, err := io.ReadFull(r, ctBuf[:ctLen]); err != nil {
			return 0, ErrUnauthorized
		}
		nonce := deriveChunkNonce(baseNonce, idx)
		aad := []byte(aadBase + "|" + strconv.FormatUint(idx, 10) + "|" + strconv.Itoa(int(flag)))
		plain, err := aead.Open(plainBuf[:0], nonce[:], ctBuf[:ctLen], aad)
		if err != nil {
			return 0, ErrUnauthorized
		}
		if idx == 0 && openWriter != nil {
			w, err = openWriter()
			if err != nil {
				return 0, err
			}
		}
		if flag == 1 {
			if len(plain) != 0 {
				return 0, ErrUnauthorized
			}
			return total, nil
		}
		total += int64(len(plain))
		if total > maxBytes {
			return 0, ErrSnapshotTooLarge
		}
		if _, err := w.Write(plain); err != nil {
			return 0, err
		}
		idx++
	}
}

func randomBytes(n int) ([]byte, error) { b := make([]byte, n); _, err := rand.Read(b); return b, err }

func generatePairingCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

func newX25519Key() (*ecdh.PrivateKey, error) { return ecdh.X25519().GenerateKey(rand.Reader) }

func derivePairKey(priv *ecdh.PrivateKey, peerPubBytes, cNonce, hNonce []byte, code string) ([]byte, error) {
	pub, err := ecdh.X25519().NewPublicKey(peerPubBytes)
	if err != nil {
		return nil, err
	}
	shared, err := priv.ECDH(pub)
	if err != nil {
		return nil, err
	}
	salt := append(append(make([]byte, 0, len(cNonce)+len(hNonce)), cNonce...), hNonce...)
	return hkdf.Key(sha256.New, shared, salt, "mytiez-lan-v2-key:"+strings.TrimSpace(code), aes256KeySize)
}

func computePairProof(code, role string, pubKey []byte, deviceID string, nonces ...[]byte) []byte {
	mac := hmac.New(sha256.New, []byte("mytiez-pair:"+strings.TrimSpace(code)))
	var lenBuf [4]byte
	for _, part := range append([][]byte{[]byte(role), pubKey, []byte(deviceID)}, nonces...) {
		binary.BigEndian.PutUint32(lenBuf[:], uint32(len(part)))
		mac.Write(lenBuf[:])
		mac.Write(part)
	}
	return mac.Sum(nil)
}

func isTimestampWithinWindow(tsStr string, now time.Time) bool {
	ms, err := strconv.ParseInt(strings.TrimSpace(tsStr), 10, 64)
	if err != nil || ms <= 0 {
		return false
	}
	d := now.Sub(time.UnixMilli(ms))
	return d >= -replayWindow && d <= replayWindow
}

func isRemoteAddrAllowed(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(remoteAddr))
	if err != nil {
		host = strings.TrimSpace(remoteAddr)
	}
	return IsPrivateOrLocalIP(net.ParseIP(strings.Trim(host, "[]")))
}

func NormalizePeerAddr(raw string, defaultPort int) string {
	s := strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(raw), "http://"), "https://"), "/")
	if s == "" {
		return ""
	}
	if defaultPort <= 0 {
		defaultPort = DefaultPort
	}
	if host, port, err := net.SplitHostPort(s); err == nil {
		if host == "" {
			return ""
		}
		if port == "" {
			port = strconv.Itoa(defaultPort)
		}
		return net.JoinHostPort(host, port)
	}
	return net.JoinHostPort(strings.Trim(s, "[]"), strconv.Itoa(defaultPort))
}

func NormalizeText(s string) string {
	if !strings.ContainsRune(s, '\r') {
		return s
	}
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

func IsPrivateOrLocalIP(ip net.IP) bool {
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast())
}

var virtualIfaceKeywords = []string{
	"docker", "wsl", "vethernet", "hyper-v", "virtualbox", "vbox", "vmware", "vmnet",
	"utun", "tun", "tap", "tailscale", "zerotier", "clash", "mihomo",
	"wireguard", "wg", "loopback", "bridge", "npcap", "teredo", "isatap", "hamachi",
}

func isVirtualInterfaceName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "meta" || strings.HasPrefix(lower, "meta ") {
		return true
	}
	for _, kw := range virtualIfaceKeywords {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

func scanPrivateIPv4Nets() (ips, bcasts []string) {
	ifaces, _ := net.Interfaces()
	var fallback []string
	seenBcast := map[string]struct{}{}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		virt := isVirtualInterfaceName(iface.Name)
		addrs, _ := iface.Addrs()
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip4 := ipNet.IP.To4()
			if ip4 == nil || !ip4.IsPrivate() {
				continue
			}
			if !virt {
				ips = append(ips, ip4.String())
				if iface.Flags&net.FlagBroadcast != 0 && len(ipNet.Mask) == 4 {
					b := net.IP{ip4[0] | ^ipNet.Mask[0], ip4[1] | ^ipNet.Mask[1], ip4[2] | ^ipNet.Mask[2], ip4[3] | ^ipNet.Mask[3]}.String()
					if _, dup := seenBcast[b]; !dup {
						seenBcast[b] = struct{}{}
						bcasts = append(bcasts, b)
					}
				}
			} else {
				fallback = append(fallback, ip4.String())
			}
		}
	}
	if len(ips) == 0 {
		ips = fallback
	}
	return ips, bcasts
}

func LocalIPv4Addrs() []string { ips, _ := scanPrivateIPv4Nets(); return ips }

func localBroadcastAddrs(port int) []string {
	_, bcasts := scanPrivateIPv4Nets()
	p := strconv.Itoa(port)
	out := make([]string, 0, len(bcasts)+1)
	for _, ip := range bcasts {
		out = append(out, net.JoinHostPort(ip, p))
	}
	return append(out, net.JoinHostPort("255.255.255.255", p))
}
