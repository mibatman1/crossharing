package core

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/mibatman1/crossharing/core/discovery"
	"github.com/mibatman1/crossharing/core/engine"
	"github.com/mibatman1/crossharing/core/netif"
	"github.com/mibatman1/crossharing/core/pairing"
	"github.com/mibatman1/crossharing/core/store"
	"github.com/mibatman1/crossharing/core/transport"
	"github.com/mibatman1/crossharing/core/webshare"
	"github.com/mibatman1/crossharing/core/wormhole"
)

// Version is the semantic version of the CroSharing core.
const Version = "1.0.0"

// Visibility controls who can see this device on the local network.
type Visibility string

const (
	VisibilityEveryone Visibility = "everyone"
	VisibilityTrusted  Visibility = "trusted"
	VisibilityHidden   Visibility = "hidden"
)

// Config holds initialization parameters passed from the host app.
type Config struct {
	DataDir    string `json:"data_dir"`
	SaveDir    string `json:"save_dir"`
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	DeviceType string `json:"device_type"`
	ListenPort int    `json:"listen_port"`
}

// Request represents a JSON-RPC style call to cs_call.
type Request struct {
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

// Response represents a JSON-RPC style response from cs_call.
type Response struct {
	OK     bool   `json:"ok"`
	Result any    `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
}

// Event represents an asynchronous event emitted to the host app.
type Event struct {
	Type    string `json:"type"`
	Payload any    `json:"payload,omitempty"`
}

// Engine is the top-level Go core controller (Facade pattern).
type Engine struct {
	mu         sync.RWMutex
	inited     bool
	config     Config
	visibility Visibility
	emitFn     func(Event)
	identity   *transport.Identity
	store      store.Store
	transfer   *engine.TransferEngine
	pairing    *pairing.Manager
	webshare   *webshare.Server
	wormhole   *wormhole.Service
	multicast  *discovery.MulticastService
	addrLister netif.AddressLister
}

// NewEngine creates a new Engine instance.
func NewEngine() *Engine {
	return &Engine{
		visibility: VisibilityEveryone,
		addrLister: netif.OSAddressLister{},
	}
}

// SetEmitter sets the callback used to send events to the host app.
func (e *Engine) SetEmitter(fn func(Event)) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.emitFn = fn
}

// OnPeerSeen implements discovery.PeerObserver.
func (e *Engine) OnPeerSeen(peer discovery.Peer) {
	e.emit("peer_found", peer)
}

// OnPeerLost implements discovery.PeerObserver.
func (e *Engine) OnPeerLost(deviceID string) {
	e.emit("peer_lost", map[string]any{"device_id": deviceID})
}

// OnTransferEvent implements engine.EventSink.
func (e *Engine) OnTransferEvent(eventType string, payload any) {
	e.emit(eventType, payload)
}

// OnWebShareEvent implements webshare.EventSink.
func (e *Engine) OnWebShareEvent(eventType string, payload any) {
	e.emit(eventType, payload)
}

func (e *Engine) emit(eventType string, payload any) {
	e.mu.RLock()
	fn := e.emitFn
	e.mu.RUnlock()
	if fn != nil {
		fn(Event{Type: eventType, Payload: payload})
	}
}

// Init initializes or re-initializes the engine idempotently.
func (e *Engine) Init(configJSON string) error {
	var cfg Config
	if configJSON != "" {
		if err := json.Unmarshal([]byte(configJSON), &cfg); err != nil {
			return fmt.Errorf("invalid config JSON: %w", err)
		}
	}
	if cfg.DeviceName == "" {
		cfg.DeviceName = "CroSharing Device"
	}
	if cfg.DeviceType == "" {
		cfg.DeviceType = defaultDeviceType()
	}
	if cfg.DeviceID == "" {
		cfg.DeviceID = randomID()
	}
	if cfg.ListenPort <= 0 {
		cfg.ListenPort = 47771
	}

	e.mu.Lock()
	if e.multicast != nil {
		e.multicast.Stop()
		e.multicast = nil
	}
	if e.transfer != nil {
		e.transfer.Stop()
		e.transfer = nil
	}
	if e.webshare != nil {
		e.webshare.Stop()
		e.webshare = nil
	}
	e.wormhole = nil
	if e.store != nil {
		_ = e.store.Close()
		e.store = nil
	}
	e.mu.Unlock()

	dbPath := ":memory:"
	if cfg.DataDir != "" {
		dbPath = filepath.Join(cfg.DataDir, "crosharing.db")
	}
	st, err := store.OpenSQLite(dbPath)
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	_ = st.PruneExpiredPartials(7 * 24 * time.Hour)

	if savedName, getErr := st.GetSetting("device_name"); getErr == nil && strings.TrimSpace(savedName) != "" {
		cfg.DeviceName = strings.TrimSpace(savedName)
	}
	if savedDir, getErr := st.GetSetting("save_dir"); getErr == nil && strings.TrimSpace(savedDir) != "" {
		cfg.SaveDir = strings.TrimSpace(savedDir)
	}

	e.mu.Lock()
	if e.identity == nil {
		id, err := transport.LoadOrCreateIdentity(st)
		if err != nil {
			e.mu.Unlock()
			_ = st.Close()
			return fmt.Errorf("create identity: %w", err)
		}
		e.identity = id
	}
	id := e.identity
	e.mu.Unlock()

	te := engine.NewTransferEngine(engine.Config{
		DeviceID:   cfg.DeviceID,
		DeviceName: cfg.DeviceName,
		DeviceType: cfg.DeviceType,
		SaveDir:    cfg.SaveDir,
	}, id, st, e)
	if ssVal, getErr := st.GetSetting("super_speed_enabled"); getErr == nil && ssVal == "true" {
		te.SetSuperSpeed(true)
	}

	pm := pairing.NewManager(cfg.DeviceID, cfg.DeviceName, cfg.DeviceType, id, st, func(dev store.TrustedDevice) {
		e.emit("peer_paired", dev)
	})
	te.SetPairHandler(pm)

	actualPort, err := te.Start(context.Background(), cfg.ListenPort)
	if err != nil {
		_ = st.Close()
		return fmt.Errorf("start transfer listener: %w", err)
	}
	cfg.ListenPort = actualPort

	wh := wormhole.NewService(cfg.SaveDir, e.emit)
	if enabledVal, getErr := st.GetSetting("internet_mode_enabled"); getErr == nil && enabledVal == "true" {
		wh.SetEnabled(true)
	}

	e.mu.Lock()
	e.config = cfg
	e.store = st
	e.transfer = te
	e.pairing = pm
	e.webshare = webshare.NewServer(e)
	e.wormhole = wh
	e.inited = true
	e.mu.Unlock()

	e.emit("core_ready", map[string]any{
		"version":     Version,
		"device_id":   cfg.DeviceID,
		"device_name": cfg.DeviceName,
		"device_type": cfg.DeviceType,
		"save_dir":    cfg.SaveDir,
		"listen_port": cfg.ListenPort,
		"fingerprint": id.Fingerprint,
		"go_os":       runtime.GOOS,
		"go_arch":     runtime.GOARCH,
	})
	return nil
}

// Shutdown cleanly stops transfer & discovery and resets the engine.
func (e *Engine) Shutdown() {
	e.mu.Lock()
	if e.multicast != nil {
		e.multicast.Stop()
		e.multicast = nil
	}
	if e.transfer != nil {
		e.transfer.Stop()
		e.transfer = nil
	}
	if e.webshare != nil {
		e.webshare.Stop()
		e.webshare = nil
	}
	e.wormhole = nil
	if e.store != nil {
		_ = e.store.Close()
		e.store = nil
	}
	e.inited = false
	e.mu.Unlock()
}

// Call dispatches a JSON request and returns a JSON response.
func (e *Engine) Call(requestJSON string) string {
	var req Request
	if err := json.Unmarshal([]byte(requestJSON), &req); err != nil {
		return marshalResp(Response{OK: false, Error: fmt.Sprintf("invalid request JSON: %v", err)})
	}

	e.mu.RLock()
	inited := e.inited
	cfg := e.config
	vis := e.visibility
	lister := e.addrLister
	id := e.identity
	st := e.store
	te := e.transfer
	pm := e.pairing
	ws := e.webshare
	wh := e.wormhole
	e.mu.RUnlock()

	if !inited && req.Method != "version" {
		return marshalResp(Response{OK: false, Error: "core not initialized"})
	}

	switch req.Method {
	case "version":
		return marshalResp(Response{
			OK: true,
			Result: map[string]any{
				"version": Version,
				"go":      runtime.Version(),
				"os":      runtime.GOOS,
				"arch":    runtime.GOARCH,
			},
		})
	case "ping":
		fp := ""
		if id != nil {
			fp = id.Fingerprint
		}
		return marshalResp(Response{
			OK: true,
			Result: map[string]any{
				"pong":        true,
				"device_id":   cfg.DeviceID,
				"device_name": cfg.DeviceName,
				"save_dir":    cfg.SaveDir,
				"super_speed": te != nil && te.SuperSpeed(),
				"listen_port": cfg.ListenPort,
				"fingerprint": fp,
				"visibility":  vis,
			},
		})
	case "get_local_ips":
		ips, err := netif.LocalIPs(lister)
		if err != nil {
			return marshalResp(Response{OK: false, Error: err.Error()})
		}
		return marshalResp(Response{OK: true, Result: map[string]any{"ips": ips}})
	case "start_discovery":
		var p struct {
			EnableMulticast *bool `json:"enable_multicast"`
		}
		if len(req.Params) > 0 {
			_ = json.Unmarshal(req.Params, &p)
		}
		useMulticast := p.EnableMulticast == nil || *p.EnableMulticast
		if useMulticast && vis != VisibilityHidden {
			svc := discovery.NewMulticastService(discovery.AnnouncePacket{
				V:        1,
				DeviceID: cfg.DeviceID,
				Name:     cfg.DeviceName,
				Type:     cfg.DeviceType,
				Port:     cfg.ListenPort,
			}, e)
			if err := svc.Start(context.Background()); err != nil {
				return marshalResp(Response{OK: false, Error: fmt.Sprintf("multicast start: %v", err)})
			}
			e.mu.Lock()
			if e.multicast != nil {
				e.multicast.Stop()
			}
			e.multicast = svc
			e.mu.Unlock()
		}
		return marshalResp(Response{OK: true, Result: map[string]any{"multicast": useMulticast && vis != VisibilityHidden}})
	case "stop_discovery":
		e.mu.Lock()
		if e.multicast != nil {
			e.multicast.Stop()
			e.multicast = nil
		}
		e.mu.Unlock()
		return marshalResp(Response{OK: true, Result: map[string]any{"stopped": true}})
	case "set_visibility":
		var p struct {
			Visibility Visibility `json:"visibility"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return marshalResp(Response{OK: false, Error: "invalid visibility params"})
		}
		switch p.Visibility {
		case VisibilityEveryone, VisibilityTrusted, VisibilityHidden:
		default:
			return marshalResp(Response{OK: false, Error: fmt.Sprintf("unknown visibility: %s", p.Visibility)})
		}
		e.mu.Lock()
		e.visibility = p.Visibility
		if p.Visibility == VisibilityHidden && e.multicast != nil {
			e.multicast.Stop()
			e.multicast = nil
		}
		e.mu.Unlock()
		return marshalResp(Response{OK: true, Result: map[string]any{"visibility": p.Visibility}})
	case "add_manual_peer":
		var p struct {
			IP   string `json:"ip"`
			Port int    `json:"port"`
			Name string `json:"name"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return marshalResp(Response{OK: false, Error: "invalid manual peer params"})
		}
		if net.ParseIP(p.IP) == nil {
			return marshalResp(Response{OK: false, Error: "invalid IP address"})
		}
		if p.Port <= 0 || p.Port > 65535 {
			p.Port = 47771
		}
		if p.Name == "" {
			p.Name = p.IP
		}
		peer := discovery.Peer{
			DeviceID: fmt.Sprintf("manual-%s-%d", p.IP, p.Port),
			Name:     p.Name,
			Type:     "unknown",
			IP:       p.IP,
			Port:     p.Port,
			Source:   "manual",
		}
		go e.OnPeerSeen(peer)
		return marshalResp(Response{OK: true, Result: peer})
	case "send_file":
		var p struct {
			IP       string `json:"ip"`
			Port     int    `json:"port"`
			FilePath string `json:"file_path"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return marshalResp(Response{OK: false, Error: "invalid send_file params"})
		}
		if te == nil {
			return marshalResp(Response{OK: false, Error: "transfer engine not running"})
		}
		tid, err := te.SendFile(context.Background(), p.IP, p.Port, p.FilePath)
		if err != nil {
			return marshalResp(Response{OK: false, Error: err.Error()})
		}
		return marshalResp(Response{OK: true, Result: map[string]any{"transfer_id": tid}})
	case "send_items":
		var p struct {
			IP         string   `json:"ip"`
			Port       int      `json:"port"`
			Paths      []string `json:"paths"`
			TransferID string   `json:"transfer_id"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return marshalResp(Response{OK: false, Error: "invalid send_items params"})
		}
		if te == nil {
			return marshalResp(Response{OK: false, Error: "transfer engine not running"})
		}
		tid, err := te.SendItems(context.Background(), p.IP, p.Port, p.Paths, p.TransferID)
		if err != nil {
			return marshalResp(Response{OK: false, Error: err.Error()})
		}
		return marshalResp(Response{OK: true, Result: map[string]any{"transfer_id": tid}})
	case "cancel_transfer":
		var p struct {
			TransferID string `json:"transfer_id"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return marshalResp(Response{OK: false, Error: "invalid cancel_transfer params"})
		}
		if te == nil {
			return marshalResp(Response{OK: false, Error: "transfer engine not running"})
		}
		return marshalResp(Response{OK: true, Result: map[string]any{"cancelled": te.CancelTransfer(p.TransferID)}})
	case "send_text":
		var p struct {
			IP   string `json:"ip"`
			Port int    `json:"port"`
			Text string `json:"text"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return marshalResp(Response{OK: false, Error: "invalid send_text params"})
		}
		if te == nil {
			return marshalResp(Response{OK: false, Error: "transfer engine not running"})
		}
		tid, err := te.SendText(context.Background(), p.IP, p.Port, p.Text)
		if err != nil {
			return marshalResp(Response{OK: false, Error: err.Error()})
		}
		return marshalResp(Response{OK: true, Result: map[string]any{"transfer_id": tid}})
	case "get_pairing_qr":
		if id == nil {
			return marshalResp(Response{OK: false, Error: "identity not ready"})
		}
		ips, _ := netif.LocalIPs(lister)
		ip := "127.0.0.1"
		if len(ips) > 0 {
			ip = ips[0]
		}
		uri := pairing.BuildQRURI(ip, cfg.ListenPort, id.Fingerprint, cfg.DeviceName, cfg.DeviceType)
		return marshalResp(Response{OK: true, Result: map[string]any{"uri": uri, "fingerprint": id.Fingerprint}})
	case "pair_by_qr":
		var p struct {
			URI    string `json:"uri"`
			IsMine bool   `json:"is_mine"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return marshalResp(Response{OK: false, Error: "invalid pair_by_qr params"})
		}
		if pm == nil {
			return marshalResp(Response{OK: false, Error: "pairing not ready"})
		}
		dev, err := pm.PairByQR(context.Background(), p.URI, p.IsMine)
		if err != nil {
			return marshalResp(Response{OK: false, Error: err.Error()})
		}
		return marshalResp(Response{OK: true, Result: dev})
	case "start_code_pairing":
		if pm == nil {
			return marshalResp(Response{OK: false, Error: "pairing not ready"})
		}
		sess, err := pm.StartCodeSession()
		if err != nil {
			return marshalResp(Response{OK: false, Error: err.Error()})
		}
		return marshalResp(Response{OK: true, Result: map[string]any{"code": sess.Code, "expires_at": sess.ExpiresAt.Unix()}})
	case "pair_with_code":
		var p struct {
			IP     string `json:"ip"`
			Port   int    `json:"port"`
			Code   string `json:"code"`
			IsMine bool   `json:"is_mine"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return marshalResp(Response{OK: false, Error: "invalid pair_with_code params"})
		}
		if pm == nil {
			return marshalResp(Response{OK: false, Error: "pairing not ready"})
		}
		dev, err := pm.PairWithCode(context.Background(), p.IP, p.Port, p.Code, p.IsMine)
		if err != nil {
			return marshalResp(Response{OK: false, Error: err.Error()})
		}
		return marshalResp(Response{OK: true, Result: dev})
	case "list_trusted":
		if st == nil {
			return marshalResp(Response{OK: true, Result: map[string]any{"devices": []any{}}})
		}
		list, err := st.ListTrustedDevices()
		if err != nil {
			return marshalResp(Response{OK: false, Error: err.Error()})
		}
		if list == nil {
			list = []store.TrustedDevice{}
		}
		return marshalResp(Response{OK: true, Result: map[string]any{"devices": list}})
	case "set_device_mine":
		var p struct {
			DeviceID string `json:"device_id"`
			IsMine   bool   `json:"is_mine"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return marshalResp(Response{OK: false, Error: "invalid set_device_mine params"})
		}
		if st == nil {
			return marshalResp(Response{OK: false, Error: "store not ready"})
		}
		if err := st.SetDeviceMine(p.DeviceID, p.IsMine); err != nil {
			return marshalResp(Response{OK: false, Error: err.Error()})
		}
		return marshalResp(Response{OK: true, Result: map[string]any{"updated": true}})
	case "remove_trusted":
		var p struct {
			DeviceID string `json:"device_id"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return marshalResp(Response{OK: false, Error: "invalid remove_trusted params"})
		}
		if st == nil {
			return marshalResp(Response{OK: false, Error: "store not ready"})
		}
		if err := st.RemoveTrustedDevice(p.DeviceID); err != nil {
			return marshalResp(Response{OK: false, Error: err.Error()})
		}
		return marshalResp(Response{OK: true, Result: map[string]any{"removed": true}})
	case "start_browser_share":
		if ws == nil {
			return marshalResp(Response{OK: false, Error: "webshare not ready"})
		}
		var p struct {
			Mode  webshare.Mode `json:"mode"`
			Paths []string      `json:"paths"`
			PIN   string        `json:"pin"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return marshalResp(Response{OK: false, Error: "invalid start_browser_share params"})
		}
		ips, _ := netif.LocalIPs(lister)
		lanIP := "127.0.0.1"
		if len(ips) > 0 {
			lanIP = ips[0]
		}
		st, err := ws.Start(lanIP, p.Mode, p.Paths, cfg.SaveDir, p.PIN)
		if err != nil {
			return marshalResp(Response{OK: false, Error: err.Error()})
		}
		return marshalResp(Response{OK: true, Result: st})
	case "stop_browser_share":
		if ws != nil {
			ws.Stop()
		}
		return marshalResp(Response{OK: true, Result: map[string]any{"stopped": true}})
	case "browser_share_status":
		if ws == nil {
			return marshalResp(Response{OK: true, Result: webshare.Status{Active: false}})
		}
		return marshalResp(Response{OK: true, Result: ws.Status()})
	case "get_setting":
		var p struct {
			Key string `json:"key"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil || p.Key == "" {
			return marshalResp(Response{OK: false, Error: "invalid get_setting params"})
		}
		if st == nil {
			return marshalResp(Response{OK: true, Result: map[string]any{"value": ""}})
		}
		val, err := st.GetSetting(p.Key)
		if err != nil {
			return marshalResp(Response{OK: false, Error: err.Error()})
		}
		return marshalResp(Response{OK: true, Result: map[string]any{"value": val}})
	case "set_setting":
		var p struct {
			Key   string `json:"key"`
			Value string `json:"value"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil || p.Key == "" {
			return marshalResp(Response{OK: false, Error: "invalid set_setting params"})
		}
		if st == nil {
			return marshalResp(Response{OK: false, Error: "store not ready"})
		}
		if err := st.SetSetting(p.Key, p.Value); err != nil {
			return marshalResp(Response{OK: false, Error: err.Error()})
		}
		if p.Key == "internet_mode_enabled" && wh != nil {
			wh.SetEnabled(p.Value == "true")
		}
		return marshalResp(Response{OK: true, Result: map[string]any{"saved": true}})
	case "set_device_name":
		var p struct {
			DeviceName string `json:"device_name"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return marshalResp(Response{OK: false, Error: "invalid set_device_name params"})
		}
		name := strings.TrimSpace(p.DeviceName)
		if name == "" {
			return marshalResp(Response{OK: false, Error: "device_name cannot be empty"})
		}
		if len(name) > 64 {
			name = name[:64]
		}
		if st != nil {
			if err := st.SetSetting("device_name", name); err != nil {
				return marshalResp(Response{OK: false, Error: err.Error()})
			}
		}
		e.mu.Lock()
		e.config.DeviceName = name
		hasMulticast := e.multicast != nil
		if e.multicast != nil {
			e.multicast.Stop()
			e.multicast = nil
		}
		e.mu.Unlock()
		if te != nil {
			te.SetDeviceName(name)
		}
		if pm != nil {
			pm.SetDeviceName(name)
		}
		if hasMulticast && vis != VisibilityHidden {
			svc := discovery.NewMulticastService(discovery.AnnouncePacket{
				V:        1,
				DeviceID: cfg.DeviceID,
				Name:     name,
				Type:     cfg.DeviceType,
				Port:     cfg.ListenPort,
			}, e)
			if err := svc.Start(context.Background()); err == nil {
				e.mu.Lock()
				e.multicast = svc
				e.mu.Unlock()
			}
		}
		return marshalResp(Response{OK: true, Result: map[string]any{"device_name": name}})
	case "set_save_dir":
		var p struct {
			SaveDir string `json:"save_dir"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return marshalResp(Response{OK: false, Error: "invalid set_save_dir params"})
		}
		dir := strings.TrimSpace(p.SaveDir)
		if dir == "" {
			return marshalResp(Response{OK: false, Error: "save_dir cannot be empty"})
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return marshalResp(Response{OK: false, Error: fmt.Sprintf("create save_dir: %v", err)})
		}
		if st != nil {
			if err := st.SetSetting("save_dir", dir); err != nil {
				return marshalResp(Response{OK: false, Error: err.Error()})
			}
		}
		e.mu.Lock()
		e.config.SaveDir = dir
		e.mu.Unlock()
		if te != nil {
			te.SetSaveDir(dir)
		}
		if wh != nil {
			wh.SetSaveDir(dir)
		}
		return marshalResp(Response{OK: true, Result: map[string]any{"save_dir": dir}})
	case "set_super_speed":
		var p struct {
			Enabled bool `json:"enabled"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return marshalResp(Response{OK: false, Error: "invalid set_super_speed params"})
		}
		if st != nil {
			val := "false"
			if p.Enabled {
				val = "true"
			}
			if err := st.SetSetting("super_speed_enabled", val); err != nil {
				return marshalResp(Response{OK: false, Error: err.Error()})
			}
		}
		if te != nil {
			te.SetSuperSpeed(p.Enabled)
		}
		return marshalResp(Response{OK: true, Result: map[string]any{"enabled": p.Enabled}})
	case "set_internet_mode":
		var p struct {
			Enabled bool `json:"enabled"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return marshalResp(Response{OK: false, Error: "invalid set_internet_mode params"})
		}
		if st != nil {
			val := "false"
			if p.Enabled {
				val = "true"
			}
			if err := st.SetSetting("internet_mode_enabled", val); err != nil {
				return marshalResp(Response{OK: false, Error: err.Error()})
			}
		}
		if wh != nil {
			wh.SetEnabled(p.Enabled)
		}
		return marshalResp(Response{OK: true, Result: map[string]any{"enabled": p.Enabled}})
	case "internet_send":
		var p struct {
			Paths []string `json:"paths"`
			Text  string   `json:"text"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return marshalResp(Response{OK: false, Error: "invalid internet_send params"})
		}
		if wh == nil {
			return marshalResp(Response{OK: false, Error: "wormhole service not initialized"})
		}
		snap, err := wh.Send(p.Paths, p.Text)
		if err != nil {
			return marshalResp(Response{OK: false, Error: err.Error()})
		}
		return marshalResp(Response{OK: true, Result: snap})
	case "internet_receive":
		var p struct {
			Code string `json:"code"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return marshalResp(Response{OK: false, Error: "invalid internet_receive params"})
		}
		if wh == nil {
			return marshalResp(Response{OK: false, Error: "wormhole service not initialized"})
		}
		snap, err := wh.Receive(p.Code)
		if err != nil {
			return marshalResp(Response{OK: false, Error: err.Error()})
		}
		return marshalResp(Response{OK: true, Result: snap})
	case "internet_cancel":
		var p struct {
			SessionID string `json:"session_id"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil || p.SessionID == "" {
			return marshalResp(Response{OK: false, Error: "invalid internet_cancel params"})
		}
		if wh == nil {
			return marshalResp(Response{OK: false, Error: "wormhole service not initialized"})
		}
		if err := wh.Cancel(p.SessionID); err != nil {
			return marshalResp(Response{OK: false, Error: err.Error()})
		}
		return marshalResp(Response{OK: true, Result: map[string]any{"cancelled": true}})
	case "internet_status":
		if wh == nil {
			return marshalResp(Response{OK: true, Result: map[string]any{"enabled": false, "sessions": []any{}}})
		}
		return marshalResp(Response{OK: true, Result: wh.Status()})
	case "respond_transfer":
		var p struct {
			TransferID string `json:"transfer_id"`
			Accept     bool   `json:"accept"`
			SaveDir    string `json:"save_dir"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return marshalResp(Response{OK: false, Error: "invalid respond_transfer params"})
		}
		if te == nil {
			return marshalResp(Response{OK: false, Error: "transfer engine not running"})
		}
		if p.SaveDir != "" {
			te.SetSaveDir(p.SaveDir)
		}
		if err := te.RespondTransfer(p.TransferID, p.Accept); err != nil {
			return marshalResp(Response{OK: false, Error: err.Error()})
		}
		return marshalResp(Response{OK: true, Result: map[string]any{"accepted": p.Accept}})
	case "emit_test_event":
		var p map[string]any
		if len(req.Params) > 0 {
			_ = json.Unmarshal(req.Params, &p)
		}
		if p == nil {
			p = map[string]any{"message": "hello from Go"}
		}
		go e.emit("test_event", p)
		return marshalResp(Response{OK: true, Result: map[string]any{"emitted": true}})
	default:
		return marshalResp(Response{OK: false, Error: fmt.Sprintf("unknown method: %s", req.Method)})
	}
}

func defaultDeviceType() string {
	switch runtime.GOOS {
	case "ios", "android":
		return "phone"
	default:
		return "laptop"
	}
}

func randomID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func marshalResp(r Response) string {
	b, err := json.Marshal(r)
	if err != nil {
		return `{"ok":false,"error":"marshal error"}`
	}
	return string(b)
}
