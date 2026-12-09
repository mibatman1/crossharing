// Package pairing implements QR-code and 6-digit SPAKE2 device pairing.
package pairing

import (
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/fxamacker/cbor/v2"
	"github.com/mibatman1/crossharing/core/proto"
	"github.com/mibatman1/crossharing/core/store"
	"github.com/mibatman1/crossharing/core/transport"
	"github.com/quic-go/quic-go"
	"salsa.debian.org/vasudev/gospake2"
)

const (
	CodeTTL         = 2 * time.Minute
	MaxCodeAttempts = 3
)

// QRPayload holds the parsed fields from a crosharing://pair?... URI.
type QRPayload struct {
	IP          string `json:"ip"`
	Port        int    `json:"port"`
	Fingerprint string `json:"fp"`
	Name        string `json:"name"`
	Type        string `json:"type"`
}

// BuildQRURI formats a QR pairing link for this device.
func BuildQRURI(ip string, port int, fp, name, deviceType string) string {
	q := url.Values{}
	q.Set("ip", ip)
	q.Set("port", strconv.Itoa(port))
	q.Set("fp", fp)
	q.Set("name", name)
	q.Set("type", deviceType)
	return (&url.URL{
		Scheme:   "crosharing",
		Host:     "pair",
		RawQuery: q.Encode(),
	}).String()
}

// ParseQRURI validates and decodes a crosharing://pair?... URI.
func ParseQRURI(raw string) (*QRPayload, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid QR URI: %w", err)
	}
	if u.Scheme != "crosharing" || u.Host != "pair" {
		return nil, errors.New("not a CroSharing pairing QR")
	}
	q := u.Query()
	ip := q.Get("ip")
	if net.ParseIP(ip) == nil {
		return nil, errors.New("invalid IP in QR")
	}
	port, err := strconv.Atoi(q.Get("port"))
	if err != nil || port <= 0 || port > 65535 {
		return nil, errors.New("invalid port in QR")
	}
	fp := q.Get("fp")
	if fp == "" {
		return nil, errors.New("missing fingerprint in QR")
	}
	name := q.Get("name")
	if name == "" {
		name = ip
	}
	devType := q.Get("type")
	if devType == "" {
		devType = "unknown"
	}
	return &QRPayload{
		IP:          ip,
		Port:        port,
		Fingerprint: fp,
		Name:        name,
		Type:        devType,
	}, nil
}

// CodeSession holds an active 6-digit pairing code on the receiving side.
type CodeSession struct {
	Code      string
	ExpiresAt time.Time
	Attempts  int
}

// Manager coordinates QR and 6-digit SPAKE2 pairing on a device.
type Manager struct {
	deviceID   string
	deviceName string
	deviceType string
	identity   *transport.Identity
	store      store.Store
	onPaired   func(store.TrustedDevice)

	mu      sync.Mutex
	session *CodeSession
}

// SetDeviceName updates the device name included in future pairing handshakes.
func (m *Manager) SetDeviceName(name string) {
	m.mu.Lock()
	m.deviceName = name
	m.mu.Unlock()
}

// NewManager creates a pairing Manager.
func NewManager(
	deviceID, deviceName, deviceType string,
	id *transport.Identity,
	st store.Store,
	onPaired func(store.TrustedDevice),
) *Manager {
	return &Manager{
		deviceID:   deviceID,
		deviceName: deviceName,
		deviceType: deviceType,
		identity:   id,
		store:      st,
		onPaired:   onPaired,
	}
}

// StartCodeSession generates a fresh 6-digit pairing code valid for 2 minutes.
func (m *Manager) StartCodeSession() (CodeSession, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return CodeSession{}, err
	}
	sess := CodeSession{
		Code:      fmt.Sprintf("%06d", n.Int64()),
		ExpiresAt: time.Now().Add(CodeTTL),
	}
	m.mu.Lock()
	m.session = &sess
	m.mu.Unlock()
	return sess, nil
}

// PairByQR connects to a peer using its scanned QR URI, verifies its exact
// certificate fingerprint, and pins both devices as trusted.
func (m *Manager) PairByQR(ctx context.Context, rawURI string, isMine bool) (*store.TrustedDevice, error) {
	qr, err := ParseQRURI(rawURI)
	if err != nil {
		return nil, err
	}

	addr := net.JoinHostPort(qr.IP, strconv.Itoa(qr.Port))
	// Pin the TLS handshake to the exact fingerprint from the QR code!
	tlsCfg := m.identity.ClientTLSConfig(func(peerFP string) error {
		if peerFP != qr.Fingerprint {
			return fmt.Errorf("fingerprint mismatch: expected %s, got %s", qr.Fingerprint, peerFP)
		}
		return nil
	})

	conn, err := quic.DialAddr(ctx, addr, tlsCfg, &quic.Config{MaxIdleTimeout: 15 * time.Second})
	if err != nil {
		return nil, fmt.Errorf("connect %s: %w", addr, err)
	}
	defer conn.CloseWithError(0, "done")

	ctrl, err := conn.OpenStreamSync(ctx)
	if err != nil {
		return nil, err
	}

	peerHello, err := m.exchangeHello(ctrl)
	if err != nil {
		return nil, err
	}
	if err := proto.WriteControl(ctrl, proto.MsgPairQR, proto.PairQR{IsMine: isMine}); err != nil {
		return nil, err
	}
	ack, err := proto.ReadControl(ctrl)
	if err != nil || ack.Type != proto.MsgPairDone {
		return nil, fmt.Errorf("peer rejected QR pairing: %v", err)
	}

	dev := store.TrustedDevice{
		DeviceID:    peerHello.DeviceID,
		Name:        peerHello.DeviceName,
		Type:        peerHello.DeviceType,
		Fingerprint: qr.Fingerprint,
		IsMine:      isMine,
		PairedAt:    time.Now().Unix(),
		LastSeenAt:  time.Now().Unix(),
		LastIP:      qr.IP,
	}
	if m.store != nil {
		if err := m.store.SaveTrustedDevice(dev); err != nil {
			return nil, err
		}
	}
	if m.onPaired != nil {
		m.onPaired(dev)
	}
	if isMine && m.store != nil {
		_, _ = m.SyncTrustToPeer(ctx, qr.IP, qr.Port, qr.Fingerprint)
	}
	return &dev, nil
}

// PairWithCode connects to a peer and runs a SPAKE2 handshake over the 6-digit code.
func (m *Manager) PairWithCode(ctx context.Context, ip string, port int, code string, isMine bool) (*store.TrustedDevice, error) {
	if len(code) != 6 {
		return nil, errors.New("pairing code must be 6 digits")
	}
	addr := net.JoinHostPort(ip, strconv.Itoa(port))
	conn, err := quic.DialAddr(ctx, addr, m.identity.ClientTLSConfig(nil), &quic.Config{MaxIdleTimeout: 15 * time.Second})
	if err != nil {
		return nil, fmt.Errorf("connect %s: %w", addr, err)
	}
	defer conn.CloseWithError(0, "done")

	peerFP, err := transport.PeerFingerprint(conn)
	if err != nil {
		return nil, err
	}
	tlsState := conn.ConnectionState().TLS
	ekm, err := tlsState.ExportKeyingMaterial("crosharing-pair-v1", nil, 32)
	if err != nil {
		return nil, err
	}

	ctrl, err := conn.OpenStreamSync(ctx)
	if err != nil {
		return nil, err
	}
	peerHello, err := m.exchangeHello(ctrl)
	if err != nil {
		return nil, err
	}

	spake := gospake2.SPAKE2A(
		gospake2.NewPassword(code),
		gospake2.NewIdentityA("initiator"),
		gospake2.NewIdentityB("responder"),
	)
	msgA := spake.Start()
	if err := proto.WriteControl(ctrl, proto.MsgPairCode, proto.PairCodeStart{MsgA: msgA}); err != nil {
		return nil, err
	}

	respEnv, err := proto.ReadControl(ctrl)
	if err != nil {
		return nil, err
	}
	if respEnv.Type == proto.MsgPairFail {
		var res proto.PairResult
		_ = cbor.Unmarshal(respEnv.Payload, &res)
		return nil, errors.New(res.Reason)
	}
	if respEnv.Type != proto.MsgPairMsg {
		return nil, fmt.Errorf("expected PAIR_MSG, got %s", respEnv.Type)
	}
	var msgB proto.PairCodeMsg
	if err := cbor.Unmarshal(respEnv.Payload, &msgB); err != nil {
		return nil, err
	}

	sharedKey, err := spake.Finish(msgB.MsgB)
	if err != nil {
		return nil, fmt.Errorf("SPAKE2 finish: %w", err)
	}

	// Verify responder's HMAC tag (proves responder knows the 6-digit code).
	wantTagB := computeConfirmTag(sharedKey, ekm, "responder")
	if subtle.ConstantTimeCompare(msgB.Tag, wantTagB) != 1 {
		_ = proto.WriteControl(ctrl, proto.MsgPairFail, proto.PairResult{Reason: "wrong pairing code"})
		return nil, errors.New("wrong pairing code")
	}

	// Send initiator's HMAC confirmation tag.
	tagA := computeConfirmTag(sharedKey, ekm, "initiator")
	if err := proto.WriteControl(ctrl, proto.MsgPairMsg, proto.PairCodeMsg{Tag: tagA}); err != nil {
		return nil, err
	}

	doneEnv, err := proto.ReadControl(ctrl)
	if err != nil {
		return nil, err
	}
	if doneEnv.Type == proto.MsgPairFail {
		var res proto.PairResult
		_ = cbor.Unmarshal(doneEnv.Payload, &res)
		return nil, errors.New(res.Reason)
	}
	if doneEnv.Type != proto.MsgPairDone {
		return nil, fmt.Errorf("unexpected pairing response %s", doneEnv.Type)
	}

	dev := store.TrustedDevice{
		DeviceID:    peerHello.DeviceID,
		Name:        peerHello.DeviceName,
		Type:        peerHello.DeviceType,
		Fingerprint: peerFP,
		IsMine:      isMine,
		PairedAt:    time.Now().Unix(),
		LastSeenAt:  time.Now().Unix(),
		LastIP:      ip,
	}
	if m.store != nil {
		if err := m.store.SaveTrustedDevice(dev); err != nil {
			return nil, err
		}
	}
	if m.onPaired != nil {
		m.onPaired(dev)
	}
	if isMine && m.store != nil {
		_, _ = m.SyncTrustToPeer(ctx, ip, port, peerFP)
	}
	return &dev, nil
}

// HandleIncomingPair handles PAIR_QR or PAIR_CODE on an already-opened control stream.
func (m *Manager) HandleIncomingPair(conn *quic.Conn, ctrl *quic.Stream, peerHello proto.Hello, firstEnv proto.Envelope) {
	peerFP, err := transport.PeerFingerprint(conn)
	if err != nil {
		return
	}
	remoteIP := ""
	if udpAddr, ok := conn.RemoteAddr().(*net.UDPAddr); ok {
		remoteIP = udpAddr.IP.String()
	}

	switch firstEnv.Type {
	case proto.MsgPairQR:
		dev := store.TrustedDevice{
			DeviceID:    peerHello.DeviceID,
			Name:        peerHello.DeviceName,
			Type:        peerHello.DeviceType,
			Fingerprint: peerFP,
			PairedAt:    time.Now().Unix(),
			LastSeenAt:  time.Now().Unix(),
			LastIP:      remoteIP,
		}
		if m.store != nil {
			if err := m.store.SaveTrustedDevice(dev); err != nil {
				_ = proto.WriteControl(ctrl, proto.MsgPairFail, proto.PairResult{Reason: err.Error()})
				return
			}
		}
		_ = proto.WriteControl(ctrl, proto.MsgPairDone, proto.PairResult{OK: true})
		if m.onPaired != nil {
			m.onPaired(dev)
		}

	case proto.MsgPairCode:
		var start proto.PairCodeStart
		if err := cbor.Unmarshal(firstEnv.Payload, &start); err != nil {
			return
		}
		m.mu.Lock()
		sess := m.session
		if sess == nil || time.Now().After(sess.ExpiresAt) {
			m.session = nil
			m.mu.Unlock()
			_ = proto.WriteControl(ctrl, proto.MsgPairFail, proto.PairResult{Reason: "no active pairing code (or expired)"})
			return
		}
		sess.Attempts++
		if sess.Attempts > MaxCodeAttempts {
			m.session = nil
			m.mu.Unlock()
			_ = proto.WriteControl(ctrl, proto.MsgPairFail, proto.PairResult{Reason: "too many failed attempts"})
			return
		}
		code := sess.Code
		m.mu.Unlock()

		tlsState := conn.ConnectionState().TLS
	ekm, err := tlsState.ExportKeyingMaterial("crosharing-pair-v1", nil, 32)
		if err != nil {
			return
		}
		spake := gospake2.SPAKE2B(
			gospake2.NewPassword(code),
			gospake2.NewIdentityA("initiator"),
			gospake2.NewIdentityB("responder"),
		)
		msgB := spake.Start()
		sharedKey, err := spake.Finish(start.MsgA)
		if err != nil {
			_ = proto.WriteControl(ctrl, proto.MsgPairFail, proto.PairResult{Reason: err.Error()})
			return
		}
		tagB := computeConfirmTag(sharedKey, ekm, "responder")
		if err := proto.WriteControl(ctrl, proto.MsgPairMsg, proto.PairCodeMsg{MsgB: msgB, Tag: tagB}); err != nil {
			return
		}

		confirmEnv, err := proto.ReadControl(ctrl)
		if err != nil || confirmEnv.Type != proto.MsgPairMsg {
			return
		}
		var confirm proto.PairCodeMsg
		if err := cbor.Unmarshal(confirmEnv.Payload, &confirm); err != nil {
			return
		}
		wantTagA := computeConfirmTag(sharedKey, ekm, "initiator")
		if subtle.ConstantTimeCompare(confirm.Tag, wantTagA) != 1 {
			_ = proto.WriteControl(ctrl, proto.MsgPairFail, proto.PairResult{Reason: "wrong pairing code"})
			return
		}

		// Success: invalidate the single-use code and pin the peer.
		m.mu.Lock()
		m.session = nil
		m.mu.Unlock()

		dev := store.TrustedDevice{
			DeviceID:    peerHello.DeviceID,
			Name:        peerHello.DeviceName,
			Type:        peerHello.DeviceType,
			Fingerprint: peerFP,
			PairedAt:    time.Now().Unix(),
			LastSeenAt:  time.Now().Unix(),
			LastIP:      remoteIP,
		}
		if m.store != nil {
			if err := m.store.SaveTrustedDevice(dev); err != nil {
				_ = proto.WriteControl(ctrl, proto.MsgPairFail, proto.PairResult{Reason: err.Error()})
				return
			}
		}
		_ = proto.WriteControl(ctrl, proto.MsgPairDone, proto.PairResult{OK: true})
		if m.onPaired != nil {
			m.onPaired(dev)
		}

	case proto.MsgTrustSync:
		var ts proto.TrustSync
		if err := cbor.Unmarshal(firstEnv.Payload, &ts); err != nil {
			_ = proto.WriteControl(ctrl, proto.MsgPairFail, proto.PairResult{Reason: "invalid trust sync payload"})
			return
		}
		certs := conn.ConnectionState().TLS.PeerCertificates
		if len(certs) == 0 {
			return
		}
		pub, ok := certs[0].PublicKey.(ed25519.PublicKey)
		if !ok || !ed25519.Verify(pub, ts.PayloadCBOR, ts.Signature) {
			_ = proto.WriteControl(ctrl, proto.MsgPairFail, proto.PairResult{Reason: "invalid trust-list signature"})
			return
		}
		var entries []proto.TrustSyncEntry
		if err := cbor.Unmarshal(ts.PayloadCBOR, &entries); err != nil {
			_ = proto.WriteControl(ctrl, proto.MsgPairFail, proto.PairResult{Reason: "corrupt trust list"})
			return
		}
		if m.store != nil {
			for _, entry := range entries {
				if entry.DeviceID == "" || entry.DeviceID == m.deviceID || entry.Fingerprint == "" {
					continue
				}
				existing, _ := m.store.GetTrustedByDeviceID(entry.DeviceID)
				if existing != nil {
					continue
				}
				dev := store.TrustedDevice{
					DeviceID:    entry.DeviceID,
					Name:        entry.Name,
					Type:        entry.Type,
					Fingerprint: entry.Fingerprint,
					IsMine:      entry.IsMine,
					PairedAt:    time.Now().Unix(),
				}
				if err := m.store.SaveTrustedDevice(dev); err == nil && m.onPaired != nil {
					m.onPaired(dev)
				}
			}
		}
		_ = proto.WriteControl(ctrl, proto.MsgPairDone, proto.PairResult{OK: true})
	}
}

// SyncTrustToPeer exports this device's trusted list, signs it with our Ed25519
// key, and sends it to a pinned peer over QUIC.
func (m *Manager) SyncTrustToPeer(ctx context.Context, ip string, port int, expectedFP string) (int, error) {
	if m.store == nil {
		return 0, nil
	}
	list, err := m.store.ListTrustedDevices()
	if err != nil {
		return 0, err
	}
	var entries []proto.TrustSyncEntry
	for _, dev := range list {
		if dev.Fingerprint == expectedFP {
			continue
		}
		entries = append(entries, proto.TrustSyncEntry{
			DeviceID:    dev.DeviceID,
			Name:        dev.Name,
			Type:        dev.Type,
			Fingerprint: dev.Fingerprint,
			IsMine:      dev.IsMine,
		})
	}
	if len(entries) == 0 {
		return 0, nil
	}
	payloadBytes, err := cbor.Marshal(entries)
	if err != nil {
		return 0, err
	}
	sig := ed25519.Sign(m.identity.PrivateKey, payloadBytes)

	addr := net.JoinHostPort(ip, strconv.Itoa(port))
	tlsCfg := m.identity.ClientTLSConfig(func(fp string) error {
		if fp != expectedFP {
			return fmt.Errorf("fingerprint mismatch during trust sync")
		}
		return nil
	})
	conn, err := quic.DialAddr(ctx, addr, tlsCfg, &quic.Config{MaxIdleTimeout: 10 * time.Second})
	if err != nil {
		return 0, err
	}
	defer conn.CloseWithError(0, "done")

	ctrl, err := conn.OpenStreamSync(ctx)
	if err != nil {
		return 0, err
	}
	if _, err := m.exchangeHello(ctrl); err != nil {
		return 0, err
	}
	if err := proto.WriteControl(ctrl, proto.MsgTrustSync, proto.TrustSync{
		PayloadCBOR: payloadBytes,
		Signature:   sig,
	}); err != nil {
		return 0, err
	}
	ack, err := proto.ReadControl(ctrl)
	if err != nil || ack.Type != proto.MsgPairDone {
		return 0, fmt.Errorf("peer rejected trust sync: %v", err)
	}
	return len(entries), nil
}

func (m *Manager) exchangeHello(ctrl *quic.Stream) (proto.Hello, error) {
	m.mu.Lock()
	name := m.deviceName
	m.mu.Unlock()
	if err := proto.WriteControl(ctrl, proto.MsgHello, proto.Hello{
		ProtocolVersion: proto.ProtocolVersion,
		DeviceID:        m.deviceID,
		DeviceName:      name,
		DeviceType:      m.deviceType,
	}); err != nil {
		return proto.Hello{}, err
	}
	env, err := proto.ReadControl(ctrl)
	if err != nil || env.Type != proto.MsgHello {
		return proto.Hello{}, fmt.Errorf("expected HELLO, got %s (%v)", env.Type, err)
	}
	var peerHello proto.Hello
	if err := cbor.Unmarshal(env.Payload, &peerHello); err != nil {
		return proto.Hello{}, err
	}
	return peerHello, nil
}

func computeConfirmTag(sharedKey, ekm []byte, role string) []byte {
	mac := hmac.New(sha256.New, sharedKey)
	mac.Write(ekm)
	mac.Write([]byte(role))
	return mac.Sum(nil)
}
