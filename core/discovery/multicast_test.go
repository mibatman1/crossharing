package discovery

import (
	"encoding/json"
	"testing"
	"time"
)

type recordingObserver struct {
	seen []Peer
	lost []string
}

func (r *recordingObserver) OnPeerSeen(p Peer)    { r.seen = append(r.seen, p) }
func (r *recordingObserver) OnPeerLost(id string) { r.lost = append(r.lost, id) }

func TestHandlePacketIgnoresSelfAndExpiresPeers(t *testing.T) {
	obs := &recordingObserver{}
	svc := NewMulticastService(AnnouncePacket{
		DeviceID: "self-1",
		Name:     "My Mac",
		Type:     "laptop",
		Port:     47771,
	}, obs)
	svc.TTL = 5 * time.Second

	now := time.Unix(1000, 0)

	// Self packet should be ignored.
	selfBytes, _ := json.Marshal(svc.Self)
	svc.HandlePacket(selfBytes, "192.168.1.10", now)
	if len(obs.seen) != 0 {
		t.Fatalf("expected self packet to be ignored, got %v", obs.seen)
	}

	// Another device's packet should be recorded.
	otherBytes, _ := json.Marshal(AnnouncePacket{
		V:        1,
		DeviceID: "peer-2",
		Name:     "Blue Fox",
		Type:     "phone",
		Port:     47771,
	})
	svc.HandlePacket(otherBytes, "192.168.1.25", now)
	if len(obs.seen) != 1 || obs.seen[0].Name != "Blue Fox" || obs.seen[0].IP != "192.168.1.25" {
		t.Fatalf("unexpected seen peers: %v", obs.seen)
	}

	// Before TTL expires, peer stays.
	svc.PruneExpired(now.Add(4 * time.Second))
	if len(obs.lost) != 0 {
		t.Fatalf("peer expired too early: %v", obs.lost)
	}

	// After TTL expires, peer is removed and observer is notified.
	svc.PruneExpired(now.Add(6 * time.Second))
	if len(obs.lost) != 1 || obs.lost[0] != "peer-2" {
		t.Fatalf("expected peer-2 to expire, got %v", obs.lost)
	}
}
