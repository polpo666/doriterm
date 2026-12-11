package hub

import (
	"context"
	"sync"
	"time"

	"github.com/coder/websocket"

	"doriterm-relay/internal/wire"
)

type outMsg struct {
	typ  websocket.MessageType
	data []byte
}

type uplinkDataEntry struct {
	endOffset uint64
	sessionID uint32
	size      uint64
}

// wsConn wraps a single WebSocket with a dedicated writer goroutine, cumulative byte ack tracking,
// per-socket 4 MiB backpressure, and optional uplink per-session fair window accounting.
type wsConn struct {
	ws          *websocket.Conn
	isUplink    bool
	idleTimeout time.Duration

	outCh     chan outMsg
	done      chan struct{}
	writeDone chan struct{}
	closeOnce sync.Once

	mu            sync.Mutex
	closed        bool
	closeCode     uint16
	closeReason   string
	totalSent     uint64
	acked         uint64
	dataEntries   []uplinkDataEntry
	sessionUnack  map[uint32]uint64
	idleTimer     *time.Timer
	onIdleTimeout func()
}

func newWSConn(ws *websocket.Conn, isUplink bool, idleTimeout time.Duration) *wsConn {
	ws.SetReadLimit(wire.RelayMessageCap)
	c := &wsConn{
		ws:          ws,
		isUplink:    isUplink,
		idleTimeout: idleTimeout,
		outCh:       make(chan outMsg, 512),
		done:        make(chan struct{}),
		writeDone:   make(chan struct{}),
	}
	if isUplink {
		c.sessionUnack = make(map[uint32]uint64)
	}
	return c
}

func (c *wsConn) startWriter(ctx context.Context) {
	go c.writeLoop(ctx)
}

func (c *wsConn) startIdleWatch(onTimeout func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	c.onIdleTimeout = onTimeout
	c.idleTimer = time.AfterFunc(c.idleTimeout, func() {
		c.Close(wire.CloseIdleTimeout, "idle timeout")
		if onTimeout != nil {
			onTimeout()
		}
	})
}

func (c *wsConn) touchActivity() {
	c.mu.Lock()
	if !c.closed && c.idleTimer != nil {
		c.idleTimer.Reset(c.idleTimeout)
	}
	c.mu.Unlock()
}

func (c *wsConn) writeLoop(ctx context.Context) {
	defer close(c.writeDone)
	for {
		select {
		case msg := <-c.outCh:
			writeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
			err := c.ws.Write(writeCtx, msg.typ, msg.data)
			cancel()
			if err != nil {
				c.Close(wire.CloseGoingAway, "write failed")
				return
			}
		case <-c.done:
			c.mu.Lock()
			code := wire.SendableCloseCode(c.closeCode)
			reason := c.closeReason
			c.mu.Unlock()
			_ = c.ws.Close(websocket.StatusCode(code), reason)
			return
		case <-ctx.Done():
			_ = c.ws.Close(websocket.StatusGoingAway, "server shutting down")
			return
		}
	}
}

// SendText queues a text frame (ping/pong/c:<n>). Text frames are not counted in flow-control bytes.
func (c *wsConn) SendText(text string) bool {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return false
	}
	c.mu.Unlock()

	select {
	case c.outCh <- outMsg{typ: websocket.MessageText, data: []byte(text)}:
		return true
	case <-c.done:
		return false
	default:
		// Outbound queue saturated; close with backpressure timeout.
		c.Close(wire.CloseIdleTimeout, "send queue full")
		return false
	}
}

// SendClientBinary sends a binary payload to a client socket, enforcing the 4 MiB unacked cap.
func (c *wsConn) SendClientBinary(payload []byte) bool {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return false
	}
	n := uint64(len(payload))
	unacked := c.totalSent - c.acked
	if unacked+n > wire.MaxUnackedBytes {
		c.mu.Unlock()
		c.Close(wire.CloseIdleTimeout, "client backpressure exceeded")
		return false
	}
	c.totalSent += n
	c.mu.Unlock()

	return c.enqueueBinary(payload)
}

// SendUplinkControl sends a relay control frame (challenge, OPEN, CLOSE, CREDIT, PAIR_SLOT_ACK)
// to a host uplink using the 4 MiB + 64 KiB control reserve.
func (c *wsConn) SendUplinkControl(frame []byte) bool {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return false
	}
	n := uint64(len(frame))
	unacked := c.totalSent - c.acked
	if unacked+n > wire.MaxUnackedBytes+wire.UplinkControlReserveBytes {
		c.mu.Unlock()
		c.Close(wire.CloseIdleTimeout, "uplink control backpressure exceeded")
		return false
	}
	c.totalSent += n
	c.mu.Unlock()

	return c.enqueueBinary(frame)
}

type uplinkDataSendResult int

const (
	uplinkSendOK uplinkDataSendResult = iota
	uplinkSendSessionBackpressure
	uplinkSendClosed
)

// SendUplinkData sends a session DATA mux frame to a host uplink, applying contract v1.7.2/v1.7.3
// per-session fair backpressure so one heavy session cannot starve other sessions or kill the uplink.
func (c *wsConn) SendUplinkData(sessionID uint32, frame []byte, openSessionCount int) uplinkDataSendResult {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return uplinkSendClosed
	}
	n := uint64(len(frame))
	unacked := c.totalSent - c.acked
	sessUnack := c.sessionUnack[sessionID] + n

	limit := uint64(wire.MaxUnackedBytes)
	if sessUnack > wire.LightSessionBytes {
		otherSessions := openSessionCount - 1
		if otherSessions < 1 {
			otherSessions = 1
		}
		reserve := uint64(otherSessions) * wire.LightSessionBytes
		if reserve >= limit {
			limit = 0
		} else {
			limit -= reserve
		}
	}
	if unacked+n > limit {
		c.mu.Unlock()
		return uplinkSendSessionBackpressure
	}

	c.totalSent += n
	c.sessionUnack[sessionID] = sessUnack
	c.dataEntries = append(c.dataEntries, uplinkDataEntry{
		endOffset: c.totalSent,
		sessionID: sessionID,
		size:      n,
	})
	c.mu.Unlock()

	if !c.enqueueBinary(frame) {
		return uplinkSendClosed
	}
	return uplinkSendOK
}

func (c *wsConn) enqueueBinary(data []byte) bool {
	// Make an owned copy so callers can reuse buffers safely.
	cp := append([]byte(nil), data...)
	select {
	case c.outCh <- outMsg{typ: websocket.MessageBinary, data: cp}:
		return true
	case <-c.done:
		return false
	default:
		c.Close(wire.CloseIdleTimeout, "send queue full")
		return false
	}
}

// HandleAck validates and applies an `a:<n>` text message.
// Returns (delta, fullyAcked, valid).
func (c *wsConn) HandleAck(n uint64) (delta uint64, fullyAcked bool, valid bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if n < c.acked || n > c.totalSent {
		return 0, false, false
	}
	delta = n - c.acked
	c.acked = n
	fullyAcked = c.acked == c.totalSent

	if c.isUplink && len(c.dataEntries) > 0 {
		drop := 0
		for drop < len(c.dataEntries) && c.dataEntries[drop].endOffset <= c.acked {
			e := c.dataEntries[drop]
			if cur := c.sessionUnack[e.sessionID]; cur <= e.size {
				delete(c.sessionUnack, e.sessionID)
			} else {
				c.sessionUnack[e.sessionID] = cur - e.size
			}
			drop++
		}
		if drop > 0 {
			c.dataEntries = c.dataEntries[drop:]
			if len(c.dataEntries) == 0 {
				c.dataEntries = nil
			}
		}
	}
	return delta, fullyAcked, true
}

func (c *wsConn) ClearSessionAccounting(sessionID uint32) {
	if !c.isUplink {
		return
	}
	c.mu.Lock()
	delete(c.sessionUnack, sessionID)
	c.mu.Unlock()
}

func (c *wsConn) Close(code uint16, reason string) {
	c.closeOnce.Do(func() {
		c.mu.Lock()
		c.closed = true
		c.closeCode = code
		c.closeReason = reason
		if c.idleTimer != nil {
			c.idleTimer.Stop()
		}
		c.mu.Unlock()
		close(c.done)
	})
}

func (c *wsConn) Closed() <-chan struct{} {
	return c.done
}

func (c *wsConn) Wait() {
	<-c.writeDone
}
