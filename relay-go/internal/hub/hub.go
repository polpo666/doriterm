package hub

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/coder/websocket"

	"doriterm-relay/internal/config"
	"doriterm-relay/internal/ratelimit"
	"doriterm-relay/internal/store"
	"doriterm-relay/internal/wire"
)

type Hub struct {
	cfg          config.Config
	store        *store.Store
	limiter      *ratelimit.Limiter
	staticAllow  map[string]struct{}

	mu    sync.Mutex
	rooms map[string]*HostRoom
}

func New(cfg config.Config, st *store.Store, limiter *ratelimit.Limiter) *Hub {
	allow := make(map[string]struct{}, len(cfg.AllowedHosts))
	for _, id := range cfg.AllowedHosts {
		allow[id] = struct{}{}
	}
	return &Hub{
		cfg:         cfg,
		store:       st,
		limiter:     limiter,
		staticAllow: allow,
		rooms:       make(map[string]*HostRoom),
	}
}

func (h *Hub) roomFor(hostID string) *HostRoom {
	h.mu.Lock()
	defer h.mu.Unlock()
	r, ok := h.rooms[hostID]
	if !ok {
		r = newHostRoom(hostID, h)
		h.rooms[hostID] = r
	}
	return r
}

// IsHostAllowed enforces optional static/SQLite hostId allowlisting.
func (h *Hub) IsHostAllowed(ctx context.Context, hostID string) (bool, error) {
	if !h.cfg.RequireAllowlist && len(h.staticAllow) == 0 {
		return true, nil
	}
	if _, ok := h.staticAllow[hostID]; ok {
		return true, nil
	}
	return h.store.IsHostAllowed(ctx, hostID)
}

// ServeHost runs the full lifecycle of a `/v1/host/<hostId>` WebSocket uplink.
func (h *Hub) ServeHost(ctx context.Context, ws *websocket.Conn, hostID, relayOrigin string, opts UplinkOptions) {
	conn := newWSConn(ws, true, h.cfg.IdleTimeout)
	conn.startWriter(ctx)
	defer func() {
		conn.Close(wire.CloseNormal, "")
		conn.Wait()
	}()

	challenge := make([]byte, wire.ChallengeBytes)
	if _, err := rand.Read(challenge); err != nil {
		conn.Close(wire.CloseInternalError, "rng failure")
		return
	}
	if !conn.SendUplinkControl(challenge) {
		return
	}

	// Phase 1: Challenge-response authentication within AuthTimeout.
	authCtx, cancelAuth := context.WithTimeout(ctx, h.cfg.AuthTimeout)
	signPub, ok := h.awaitHostAuth(authCtx, conn, hostID, relayOrigin, challenge)
	cancelAuth()
	if !ok {
		return
	}

	allowed, err := h.IsHostAllowed(ctx, hostID)
	if err != nil {
		slog.Error("allowlist check failed", "hostId", hostID, "err", err)
		conn.Close(wire.CloseInternalError, "allowlist error")
		return
	}
	if !allowed {
		slog.Warn("host rejected by allowlist", "hostId", hostID)
		conn.Close(wire.CloseRelayAuthFailed, "host not allowed")
		return
	}

	// Phase 2: Attach uplink to room and pump frames.
	room := h.roomFor(hostID)
	u := room.AttachUplink(conn, signPub, opts)
	defer room.DetachUplink(u)

	conn.startIdleWatch(nil)
	slog.Info("host uplink connected", "hostId", hostID, "credit", opts.Credit, "batch", opts.Batch)
	defer slog.Info("host uplink disconnected", "hostId", hostID)

	for {
		typ, data, err := ws.Read(ctx)
		if err != nil {
			return
		}
		conn.touchActivity()
		switch typ {
		case websocket.MessageText:
			text := string(data)
			if text == wire.PingText {
				conn.SendText(wire.PongText)
				continue
			}
			if ack, valid := wire.ParseAck(text); valid {
				if _, _, ok := conn.HandleAck(ack); !ok {
					conn.Close(wire.CloseRelayProtocolError, "invalid ack")
					return
				}
				continue
			}
			conn.Close(wire.CloseUnsupportedData, "unexpected text message")
			return
		case websocket.MessageBinary:
			room.HandleUplinkMessage(ctx, u, data)
		default:
			conn.Close(wire.CloseUnsupportedData, "unsupported frame")
			return
		}
	}
}

func (h *Hub) awaitHostAuth(
	authCtx context.Context,
	conn *wsConn,
	hostID, relayOrigin string,
	challenge []byte,
) ([]byte, bool) {
	for {
		typ, data, err := conn.ws.Read(authCtx)
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				conn.Close(wire.CloseRelayAuthFailed, "auth timeout")
			}
			return nil, false
		}
		switch typ {
		case websocket.MessageText:
			text := string(data)
			if text == wire.PingText {
				conn.SendText(wire.PongText)
				continue
			}
			if ack, valid := wire.ParseAck(text); valid {
				if _, _, ok := conn.HandleAck(ack); !ok {
					conn.Close(wire.CloseRelayProtocolError, "invalid ack")
					return nil, false
				}
				continue
			}
			conn.Close(wire.CloseRelayAuthFailed, "expected binary auth answer")
			return nil, false
		case websocket.MessageBinary:
			signPub, ok := wire.VerifyAuthAnswer(relayOrigin, hostID, challenge, data)
			if !ok {
				conn.Close(wire.CloseRelayAuthFailed, "invalid auth signature")
				return nil, false
			}
			return signPub, true
		default:
			conn.Close(wire.CloseRelayAuthFailed, "unexpected message type")
			return nil, false
		}
	}
}

// ServeClient runs the full lifecycle of a `/v1/client/<hostId>` or `/v1/restore/<hostId>` WebSocket.
func (h *Hub) ServeClient(ctx context.Context, ws *websocket.Conn, hostID string, opts ClientOptions) {
	conn := newWSConn(ws, false, h.cfg.IdleTimeout)
	conn.startWriter(ctx)
	defer func() {
		conn.Close(wire.CloseNormal, "")
		conn.Wait()
	}()

	room := h.roomFor(hostID)
	if !room.IsOnline() {
		conn.Close(wire.CloseHostOffline, "host offline")
		return
	}

	if opts.PairSlot != "" {
		belongs, err := h.store.PairSlotBelongsTo(ctx, opts.PairSlot, hostID, time.Now().UnixMilli())
		if err != nil {
			slog.Error("pair slot check failed", "slot", opts.PairSlot, "err", err)
			conn.Close(wire.CloseInternalError, "store error")
			return
		}
		if !belongs {
			conn.Close(wire.ClosePairSlotUnknown, "pairing slot unknown")
			return
		}
		if !h.limiter.AllowPairSession(opts.Source, opts.PairSlot) {
			conn.Close(wire.CloseRateLimited, "pairing budget exceeded")
			return
		}
	}

	sess, u, rejectCode, rejectReason := room.OpenClient(conn, opts)
	if rejectCode != 0 {
		conn.Close(rejectCode, rejectReason)
		return
	}

	conn.startIdleWatch(func() {
		room.CloseClientSession(u, sess, wire.CloseIdleTimeout, "idle timeout")
	})

	defer func() {
		room.CloseClientSession(u, sess, wire.CloseNormal, "")
	}()

	for {
		typ, data, err := ws.Read(ctx)
		if err != nil {
			var ce websocket.CloseError
			if errors.As(err, &ce) && ce.Code > 0 {
				room.CloseClientSession(u, sess, uint16(ce.Code), ce.Reason)
			} else {
				room.CloseClientSession(u, sess, wire.CloseNormal, "")
			}
			return
		}
		conn.touchActivity()
		switch typ {
		case websocket.MessageText:
			text := string(data)
			if text == wire.PingText {
				conn.SendText(wire.PongText)
				continue
			}
			if ack, valid := wire.ParseAck(text); valid {
				room.ClientAck(u, sess, ack)
				continue
			}
			room.CloseClientSession(u, sess, wire.CloseUnsupportedData, "unexpected text message")
			return
		case websocket.MessageBinary:
			room.ClientData(u, sess, data)
		default:
			room.CloseClientSession(u, sess, wire.CloseUnsupportedData, "unsupported frame")
			return
		}
	}
}

// StartMaintenance runs periodic SQLite expired-slot pruning and rate-limiter GC until ctx is canceled.
func (h *Hub) StartMaintenance(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			h.limiter.GC()
			if _, err := h.store.PruneExpiredPairSlots(ctx, time.Now().UnixMilli()); err != nil {
				slog.Warn("prune expired pair slots failed", "err", err)
			}
		}
	}
}

// Stats returns a lightweight snapshot for health/monitoring.
type Stats struct {
	OnlineHosts   int `json:"onlineHosts"`
	ActiveClients int `json:"activeClients"`
}

func (h *Hub) Stats() Stats {
	h.mu.Lock()
	rooms := make([]*HostRoom, 0, len(h.rooms))
	for _, r := range h.rooms {
		rooms = append(rooms, r)
	}
	h.mu.Unlock()

	var st Stats
	for _, r := range rooms {
		r.mu.Lock()
		if r.uplink != nil {
			st.OnlineHosts++
			st.ActiveClients += len(r.sessions)
		}
		r.mu.Unlock()
	}
	return st
}
