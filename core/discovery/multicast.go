// Package discovery handles finding nearby CroSharing devices on the LAN
// using UDP multicast as a fallback when mDNS/Bonjour is blocked.
package discovery

import (
	"context"
	"encoding/json"
	"net"
	"sync"
	"time"
)

// DefaultMulticastAddr is the shared LAN group address from the spec.
const DefaultMulticastAddr = "239.255.77.77:47771"

// Peer represents another CroSharing device found on the local network.
type Peer struct {
	DeviceID string `json:"device_id"`
	Name     string `json:"name"`
	Type     string `json:"type"` // e.g. "laptop", "phone", "tablet", "desktop"
	IP       string `json:"ip"`
	Port     int    `json:"port"`
	Source   string `json:"source"` // "multicast", "mdns", "manual"
	LastSeen int64  `json:"last_seen"`
}

// AnnouncePacket is the small JSON message broadcast on the LAN.
type AnnouncePacket struct {
	V        int    `json:"v"`
	DeviceID string `json:"device_id"`
	Name     string `json:"name"`
	Type     string `json:"type"`
	Port     int    `json:"port"`
}

// PeerObserver receives callbacks when peers appear or time out (Observer pattern).
type PeerObserver interface {
	OnPeerSeen(peer Peer)
	OnPeerLost(deviceID string)
}

// MulticastService periodically announces this device and listens for others.
type MulticastService struct {
	Self     AnnouncePacket
	Addr     string
	Interval time.Duration
	TTL      time.Duration
	Observer PeerObserver

	mu     sync.Mutex
	peers  map[string]Peer
	cancel context.CancelFunc
}

// NewMulticastService creates a multicast discovery service with safe defaults.
func NewMulticastService(self AnnouncePacket, observer PeerObserver) *MulticastService {
	if self.V == 0 {
		self.V = 1
	}
	return &MulticastService{
		Self:     self,
		Addr:     DefaultMulticastAddr,
		Interval: 2 * time.Second,
		TTL:      8 * time.Second,
		Observer: observer,
		peers:    make(map[string]Peer),
	}
}

// Start begins listening for multicast announcements and broadcasting our own.
func (m *MulticastService) Start(parent context.Context) error {
	m.Stop()

	groupAddr, err := net.ResolveUDPAddr("udp4", m.Addr)
	if err != nil {
		return err
	}

	// ListenMulticastUDP joins the multicast group on the default interface.
	recvConn, err := net.ListenMulticastUDP("udp4", nil, groupAddr)
	if err != nil {
		return err
	}

	sendConn, err := net.DialUDP("udp4", nil, groupAddr)
	if err != nil {
		_ = recvConn.Close()
		return err
	}

	ctx, cancel := context.WithCancel(parent)
	m.mu.Lock()
	m.cancel = cancel
	m.mu.Unlock()

	// Reader goroutine: listens for other devices' packets.
	go func() {
		defer recvConn.Close()
		buf := make([]byte, 2048)
		for {
			_ = recvConn.SetReadDeadline(time.Now().Add(time.Second))
			n, src, err := recvConn.ReadFromUDP(buf)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				if ne, ok := err.(net.Error); ok && ne.Timeout() {
					continue
				}
				return
			}
			m.HandlePacket(buf[:n], src.IP.String(), time.Now())
		}
	}()

	// Ticker goroutine: announces ourselves and removes expired peers.
	go func() {
		defer sendConn.Close()
		m.sendOnce(sendConn)
		ticker := time.NewTicker(m.Interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				m.sendOnce(sendConn)
				m.PruneExpired(now)
			}
		}
	}()

	return nil
}

// Stop halts broadcasting and listening. Safe to call even if not started.
func (m *MulticastService) Stop() {
	m.mu.Lock()
	cancel := m.cancel
	m.cancel = nil
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (m *MulticastService) sendOnce(conn *net.UDPConn) {
	payload, err := json.Marshal(m.Self)
	if err != nil {
		return
	}
	_, _ = conn.Write(payload)
}

// HandlePacket parses an incoming announcement and notifies the observer.
// Kept public so unit tests can feed packets directly without real sockets.
func (m *MulticastService) HandlePacket(data []byte, senderIP string, now time.Time) {
	var pkt AnnouncePacket
	if err := json.Unmarshal(data, &pkt); err != nil {
		return
	}
	// Ignore malformed packets or our own broadcasts.
	if pkt.DeviceID == "" || pkt.DeviceID == m.Self.DeviceID || pkt.Port <= 0 {
		return
	}

	peer := Peer{
		DeviceID: pkt.DeviceID,
		Name:     pkt.Name,
		Type:     pkt.Type,
		IP:       senderIP,
		Port:     pkt.Port,
		Source:   "multicast",
		LastSeen: now.Unix(),
	}

	m.mu.Lock()
	m.peers[peer.DeviceID] = peer
	m.mu.Unlock()

	if m.Observer != nil {
		m.Observer.OnPeerSeen(peer)
	}
}

// PruneExpired removes peers that haven't been heard from within TTL.
func (m *MulticastService) PruneExpired(now time.Time) {
	cutoff := now.Add(-m.TTL).Unix()
	var lost []string

	m.mu.Lock()
	for id, p := range m.peers {
		if p.LastSeen < cutoff {
			delete(m.peers, id)
			lost = append(lost, id)
		}
	}
	m.mu.Unlock()

	if m.Observer != nil {
		for _, id := range lost {
			m.Observer.OnPeerLost(id)
		}
	}
}
