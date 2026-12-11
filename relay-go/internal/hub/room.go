package hub

import (
	"context"
	"crypto/ed25519"
	"errors"
	"log/slog"
	"sync"
	"time"

	"doriterm-relay/internal/store"
	"doriterm-relay/internal/wire"
)

type UplinkOptions struct {
	Credit bool
	Batch  bool
	Source string
}

type ClientOptions struct {
	PairSlot string
	Restore  bool
	Credit   bool
	Source   string
}

type uplinkState struct {
	conn    *wsConn
	signPub ed25519.PublicKey
	opts    UplinkOptions
}

type clientSession struct {
	id       uint32
	conn     *wsConn
	opts     ClientOptions
	openedAt time.Time

	// Lifecycle fields protected exclusively by HostRoom.mu.
	closed       bool
	active       bool
	pendingTimer *time.Timer

	// Byte-accounting fields protected by leaf mutex mu (never acquire HostRoom.mu while holding mu).
	mu                   sync.Mutex
	pendingDataBytes     uint64
	clientForwardedTotal uint64
	clientInFlight       uint64
	hostCreditedTotal    uint64
	pendingClientCredit  uint64
	pendingHostCredit    uint64
}

type HostRoom struct {
	hostID string
	hub    *Hub

	mu         sync.Mutex
	uplink     *uplinkState
	sessions   map[uint32]*clientSession
	nextSessID uint32
}

func newHostRoom(hostID string, h *Hub) *HostRoom {
	return &HostRoom{
		hostID:   hostID,
		hub:      h,
		sessions: make(map[uint32]*clientSession),
	}
}

func (r *HostRoom) IsOnline() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.uplink != nil
}

// AttachUplink installs a newly authenticated host uplink, replacing any existing one (4409)
// and closing the old uplink's client sessions (4404).
func (r *HostRoom) AttachUplink(conn *wsConn, signPub ed25519.PublicKey, opts UplinkOptions) *uplinkState {
	next := &uplinkState{
		conn:    conn,
		signPub: signPub,
		opts:    opts,
	}

	r.mu.Lock()
	old := r.uplink
	var oldSessions []*clientSession
	if old != nil {
		oldSessions = make([]*clientSession, 0, len(r.sessions))
		for _, s := range r.sessions {
			s.closeLifecycleLocked()
			oldSessions = append(oldSessions, s)
		}
		r.sessions = make(map[uint32]*clientSession)
	}
	r.uplink = next
	r.mu.Unlock()

	for _, s := range oldSessions {
		s.conn.Close(wire.CloseHostOffline, "host uplink replaced")
	}
	if old != nil {
		old.conn.Close(wire.CloseUplinkReplaced, "uplink replaced")
	}
	return next
}

// DetachUplink removes u if it is still the active uplink and closes all its client sessions with 4404.
func (r *HostRoom) DetachUplink(u *uplinkState) {
	r.mu.Lock()
	if r.uplink != u {
		r.mu.Unlock()
		return
	}
	r.uplink = nil
	oldSessions := make([]*clientSession, 0, len(r.sessions))
	for _, s := range r.sessions {
		s.closeLifecycleLocked()
		oldSessions = append(oldSessions, s)
	}
	r.sessions = make(map[uint32]*clientSession)
	r.mu.Unlock()

	for _, s := range oldSessions {
		s.conn.Close(wire.CloseHostOffline, "host offline")
	}
}

// OpenClient attaches a client WebSocket to the room, enforcing pending caps and sending OPEN (+ initial credit).
func (r *HostRoom) OpenClient(conn *wsConn, opts ClientOptions) (*clientSession, *uplinkState, uint16, string) {
	r.mu.Lock()
	u := r.uplink
	if u == nil {
		r.mu.Unlock()
		return nil, nil, wire.CloseHostOffline, "host offline"
	}

	// Enforce pending session cap (8): evict oldest pending from the source holding the most pending sockets.
	var evicted *clientSession
	if r.pendingCountLocked() >= wire.MaxPendingSessions {
		evicted = r.pickPendingEvictionLocked()
		if evicted != nil {
			evicted.closeLifecycleLocked()
			delete(r.sessions, evicted.id)
		}
	}

	sessID := r.allocSessionIDLocked()
	sess := &clientSession{
		id:       sessID,
		conn:     conn,
		opts:     opts,
		openedAt: time.Now(),
	}
	r.sessions[sessID] = sess
	uConn := u.conn
	hostCredit := u.opts.Credit
	r.mu.Unlock()

	if evicted != nil {
		uConn.ClearSessionAccounting(evicted.id)
		evicted.conn.Close(wire.CloseRateLimited, "evicted from pending queue")
		uConn.SendUplinkControl(wire.EncodeClose(evicted.id, wire.CloseRateLimited))
	}

	// Send OPEN to host.
	var openFrame []byte
	var err error
	if opts.Restore {
		openFrame = wire.EncodeRestoreOpen(sessID)
	} else {
		openFrame, err = wire.EncodeOpen(sessID, opts.PairSlot)
		if err != nil {
			r.removeSession(sessID, sess)
			return nil, nil, wire.CloseRelayProtocolError, "invalid pair slot"
		}
	}
	if !uConn.SendUplinkControl(openFrame) {
		r.removeSession(sessID, sess)
		return nil, nil, wire.CloseHostOffline, "host offline"
	}

	// Session credit opt-in handshake (contract v1.4).
	if hostCredit {
		uConn.SendUplinkControl(wire.EncodeCredit(sessID, 0))
		if opts.Credit {
			conn.SendText(wire.EncodeCreditText(0))
		}
	}

	// Start pending timeout: host must send its first DATA before PendingTimeout.
	r.mu.Lock()
	if !sess.closed && !sess.active && r.sessions[sessID] == sess {
		sess.pendingTimer = time.AfterFunc(r.hub.cfg.PendingTimeout, func() {
			r.timeoutPendingSession(u, sess)
		})
	}
	r.mu.Unlock()

	return sess, u, 0, ""
}

func (r *HostRoom) timeoutPendingSession(u *uplinkState, sess *clientSession) {
	r.mu.Lock()
	if sess.closed || sess.active || r.sessions[sess.id] != sess {
		r.mu.Unlock()
		return
	}
	sess.closeLifecycleLocked()
	delete(r.sessions, sess.id)
	r.mu.Unlock()

	u.conn.ClearSessionAccounting(sess.id)
	u.conn.SendUplinkControl(wire.EncodeClose(sess.id, wire.CloseIdleTimeout))
	sess.conn.Close(wire.CloseIdleTimeout, "pending session timed out")
}

// ClientData forwards a client's binary message to the host uplink as DATA.
func (r *HostRoom) ClientData(u *uplinkState, sess *clientSession, payload []byte) {
	if len(payload) > wire.MaxSessionSendBytes {
		r.CloseClientSession(u, sess, wire.CloseMessageTooBig, "message exceeds session cap")
		return
	}

	r.mu.Lock()
	if r.uplink != u || r.sessions[sess.id] != sess || sess.closed {
		r.mu.Unlock()
		return
	}
	isActive := sess.active
	openCount := len(r.sessions)
	r.mu.Unlock()

	n := uint64(len(payload))
	sess.mu.Lock()
	if !isActive {
		if sess.pendingDataBytes+n > wire.PendingMaxDataBytes {
			sess.mu.Unlock()
			r.CloseClientSession(u, sess, wire.CloseIdleTimeout, "pending session data cap exceeded")
			return
		}
		sess.pendingDataBytes += n
	}
	// Enforce end-to-end credit window when both ends opted in (contract v1.7.2).
	if u.opts.Credit && sess.opts.Credit {
		if sess.clientInFlight >= wire.AckIntervalBytes && sess.clientInFlight+n > wire.SessionWindowBytes {
			sess.mu.Unlock()
			r.CloseClientSession(u, sess, wire.CloseIdleTimeout, "session credit window exceeded")
			return
		}
		sess.clientInFlight += n
	}
	sess.clientForwardedTotal += n
	sess.mu.Unlock()

	frame := wire.EncodeData(sess.id, payload)
	switch u.conn.SendUplinkData(sess.id, frame, openCount) {
	case uplinkSendOK:
		return
	case uplinkSendSessionBackpressure:
		r.CloseClientSession(u, sess, wire.CloseIdleTimeout, "uplink session backpressure")
	case uplinkSendClosed:
		sess.conn.Close(wire.CloseHostOffline, "host offline")
	}
}

// ClientAck handles a client's `a:<n>` flow-control ack and relays coalesced CREDIT to a credit uplink.
func (r *HostRoom) ClientAck(u *uplinkState, sess *clientSession, ackedTotal uint64) {
	delta, fullyAcked, ok := sess.conn.HandleAck(ackedTotal)
	if !ok {
		r.CloseClientSession(u, sess, wire.CloseRelayProtocolError, "invalid ack")
		return
	}
	if !u.opts.Credit || delta == 0 {
		return
	}

	var toSend uint32
	sess.mu.Lock()
	sess.pendingHostCredit += delta
	if sess.pendingHostCredit >= wire.CreditCoalesceBytes || (fullyAcked && sess.pendingHostCredit > 0) {
		toSend = uint32(sess.pendingHostCredit)
		sess.pendingHostCredit = 0
	}
	sess.mu.Unlock()

	if toSend > 0 {
		u.conn.SendUplinkControl(wire.EncodeCredit(sess.id, toSend))
	}
}

// CloseClientSession closes the client socket and notifies the host uplink with CLOSE(sessionId, code).
func (r *HostRoom) CloseClientSession(u *uplinkState, sess *clientSession, code uint16, reason string) {
	r.mu.Lock()
	alreadyClosed := sess.closed
	removed := false
	if cur, ok := r.sessions[sess.id]; ok && cur == sess {
		delete(r.sessions, sess.id)
		removed = true
	}
	sess.closeLifecycleLocked()
	r.mu.Unlock()

	if removed && !alreadyClosed {
		u.conn.ClearSessionAccounting(sess.id)
		u.conn.SendUplinkControl(wire.EncodeClose(sess.id, wire.SendableCloseCode(code)))
	}
	sess.conn.Close(code, reason)
}

// HandleUplinkMessage decodes and processes a binary message from an authenticated host uplink.
func (r *HostRoom) HandleUplinkMessage(ctx context.Context, u *uplinkState, raw []byte) {
	frame, err := wire.DecodeMux(raw)
	if err != nil {
		u.conn.Close(wire.CloseRelayProtocolError, err.Error())
		return
	}

	if frame.Type != wire.MuxBatch {
		r.handleUplinkFrame(ctx, u, frame)
		return
	}

	if !u.opts.Batch {
		u.conn.Close(wire.CloseRelayProtocolError, "BATCH without ?batch=1")
		return
	}
	innerRaw, err := wire.DecodeBatch(frame.Payload)
	if err != nil {
		u.conn.Close(wire.CloseRelayProtocolError, err.Error())
		return
	}
	frames := make([]wire.MuxFrame, 0, len(innerRaw))
	for _, b := range innerRaw {
		f, err := wire.DecodeMux(b)
		if err != nil || f.Type == wire.MuxBatch {
			u.conn.Close(wire.CloseRelayProtocolError, "malformed inner frame in BATCH")
			return
		}
		frames = append(frames, f)
	}
	for _, f := range frames {
		select {
		case <-u.conn.Closed():
			return
		default:
		}
		r.handleUplinkFrame(ctx, u, f)
	}
}

func (r *HostRoom) handleUplinkFrame(ctx context.Context, u *uplinkState, f wire.MuxFrame) {
	switch f.Type {
	case wire.MuxData:
		r.handleHostData(u, f.SessionID, f.Payload)
	case wire.MuxClose:
		r.handleHostClose(u, f.SessionID, f.CloseCode)
	case wire.MuxPairSlot:
		r.handleHostPairSlot(ctx, u, f.Payload)
	case wire.MuxCredit:
		r.handleHostCredit(u, f.SessionID, f.Credit)
	case wire.MuxPass:
		// Relay passes are disabled; any PASS frame from host is a protocol error.
		u.conn.Close(wire.CloseRelayProtocolError, "PASS not enabled")
	case wire.MuxOpen, wire.MuxPairSlotAck:
		u.conn.Close(wire.CloseRelayProtocolError, "invalid frame direction from host")
	default:
		u.conn.Close(wire.CloseRelayProtocolError, "unknown mux frame")
	}
}

func (r *HostRoom) handleHostData(u *uplinkState, sessionID uint32, payload []byte) {
	r.mu.Lock()
	if r.uplink != u {
		r.mu.Unlock()
		return
	}
	sess := r.sessions[sessionID]
	if sess == nil || sess.closed {
		r.mu.Unlock()
		return
	}
	var promoteFailed bool
	var pairSlotToCharge string
	if !sess.active {
		if r.activeCountLocked() >= wire.MaxActiveSessions {
			promoteFailed = true
			sess.closeLifecycleLocked()
			delete(r.sessions, sessionID)
		} else {
			sess.active = true
			if sess.pendingTimer != nil {
				sess.pendingTimer.Stop()
				sess.pendingTimer = nil
			}
			pairSlotToCharge = sess.opts.PairSlot
		}
	}
	r.mu.Unlock()

	if promoteFailed {
		u.conn.ClearSessionAccounting(sessionID)
		u.conn.SendUplinkControl(wire.EncodeClose(sessionID, wire.CloseRateLimited))
		sess.conn.Close(wire.CloseRateLimited, "host active session cap full")
		return
	}

	if pairSlotToCharge != "" {
		r.hub.limiter.RecordPairSessionAnswered(pairSlotToCharge)
	}

	if !sess.conn.SendClientBinary(payload) {
		r.CloseClientSession(u, sess, wire.CloseIdleTimeout, "client backpressure")
	}
}

func (r *HostRoom) handleHostClose(u *uplinkState, sessionID uint32, code uint16) {
	r.mu.Lock()
	if r.uplink != u {
		r.mu.Unlock()
		return
	}
	sess := r.sessions[sessionID]
	if sess != nil {
		sess.closeLifecycleLocked()
		delete(r.sessions, sessionID)
	}
	r.mu.Unlock()

	if sess == nil {
		return
	}
	u.conn.ClearSessionAccounting(sessionID)
	sess.conn.Close(wire.SendableCloseCode(code), "")
}

func (r *HostRoom) handleHostCredit(u *uplinkState, sessionID uint32, bytes uint32) {
	if !u.opts.Credit {
		u.conn.Close(wire.CloseRelayProtocolError, "CREDIT without ?credit=1")
		return
	}
	r.mu.Lock()
	if r.uplink != u {
		r.mu.Unlock()
		return
	}
	sess := r.sessions[sessionID]
	closed := sess == nil || sess.closed
	r.mu.Unlock()

	if closed {
		return
	}

	var sendCredit uint32
	var invalid bool
	sess.mu.Lock()
	if sess.hostCreditedTotal+uint64(bytes) > sess.clientForwardedTotal {
		invalid = true
	} else {
		sess.hostCreditedTotal += uint64(bytes)
		if sess.clientInFlight <= uint64(bytes) {
			sess.clientInFlight = 0
		} else {
			sess.clientInFlight -= uint64(bytes)
		}
		if sess.opts.Credit {
			sess.pendingClientCredit += uint64(bytes)
			if sess.pendingClientCredit >= wire.CreditCoalesceBytes ||
				(sess.hostCreditedTotal == sess.clientForwardedTotal && sess.pendingClientCredit > 0) {
				sendCredit = uint32(sess.pendingClientCredit)
				sess.pendingClientCredit = 0
			}
		}
	}
	sess.mu.Unlock()

	if invalid {
		u.conn.Close(wire.CloseRelayProtocolError, "CREDIT exceeds forwarded bytes")
		return
	}
	if sendCredit > 0 {
		sess.conn.SendText(wire.EncodeCreditText(sendCredit))
	}
}

func (r *HostRoom) handleHostPairSlot(ctx context.Context, u *uplinkState, payload []byte) {
	req, err := wire.DecodePairSlotRequest(payload)
	if err != nil {
		if errors.Is(err, wire.ErrPairSlotNoSlot) {
			u.conn.Close(wire.CloseRelayProtocolError, "PAIR_SLOT missing valid slot")
			return
		}
		if errors.Is(err, wire.ErrPairSlotMalformed) {
			if ack, encErr := wire.EncodePairSlotAck(req.Slot, wire.PairSlotAckMalformed); encErr == nil {
				u.conn.SendUplinkControl(ack)
			}
			return
		}
		u.conn.Close(wire.CloseRelayProtocolError, err.Error())
		return
	}

	if req.Clear {
		clearedSlot, cleared, err := r.hub.store.ClearPairSlotByHost(ctx, r.hostID)
		if err != nil {
			slog.Error("clear pair slot failed", "hostId", r.hostID, "err", err)
			u.conn.Close(wire.CloseInternalError, "store error")
			return
		}
		if cleared {
			if ack, encErr := wire.EncodePairSlotAck(clearedSlot, wire.PairSlotAckRegistered); encErr == nil {
				u.conn.SendUplinkControl(ack)
			}
		}
		return
	}

	nowMs := time.Now().UnixMilli()
	status, err := r.hub.store.RegisterPairSlot(ctx, store.PairSlotRecord{
		Slot:           req.Slot,
		HostID:         r.hostID,
		SignPub:        append([]byte(nil), u.signPub...),
		NoiseStaticPub: req.NoiseStaticPub,
		HasSignature:   req.HasSignature,
		ExpiresAt:      req.ExpiresAt,
		SlotSig:        req.SlotSig,
		UpdatedAtMs:    nowMs,
	}, nowMs)
	if err != nil {
		slog.Error("register pair slot failed", "hostId", r.hostID, "slot", req.Slot, "err", err)
		u.conn.Close(wire.CloseInternalError, "store error")
		return
	}
	if ack, encErr := wire.EncodePairSlotAck(req.Slot, status); encErr == nil {
		u.conn.SendUplinkControl(ack)
	}
}

func (r *HostRoom) removeSession(sessionID uint32, expected *clientSession) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if cur, ok := r.sessions[sessionID]; ok && cur == expected {
		expected.closeLifecycleLocked()
		delete(r.sessions, sessionID)
		return true
	}
	return false
}

func (r *HostRoom) allocSessionIDLocked() uint32 {
	for {
		r.nextSessID++
		if r.nextSessID == 0 {
			r.nextSessID = 1
		}
		if _, exists := r.sessions[r.nextSessID]; !exists {
			return r.nextSessID
		}
	}
}

func (r *HostRoom) activeCountLocked() int {
	n := 0
	for _, s := range r.sessions {
		if s.active && !s.closed {
			n++
		}
	}
	return n
}

func (r *HostRoom) pendingCountLocked() int {
	n := 0
	for _, s := range r.sessions {
		if !s.active && !s.closed {
			n++
		}
	}
	return n
}

func (r *HostRoom) pickPendingEvictionLocked() *clientSession {
	counts := make(map[string]int)
	var pending []*clientSession
	for _, s := range r.sessions {
		if !s.active && !s.closed {
			pending = append(pending, s)
			counts[s.opts.Source]++
		}
	}
	if len(pending) == 0 {
		return nil
	}
	maxCount := 0
	for _, c := range counts {
		if c > maxCount {
			maxCount = c
		}
	}
	var victim *clientSession
	for _, s := range pending {
		if counts[s.opts.Source] != maxCount {
			continue
		}
		if victim == nil || s.openedAt.Before(victim.openedAt) {
			victim = s
		}
	}
	return victim
}

// Must be called while holding HostRoom.mu.
func (s *clientSession) closeLifecycleLocked() {
	s.closed = true
	if s.pendingTimer != nil {
		s.pendingTimer.Stop()
		s.pendingTimer = nil
	}
}
