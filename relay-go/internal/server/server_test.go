package server

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"doriterm-relay/internal/config"
	"doriterm-relay/internal/hub"
	"doriterm-relay/internal/ratelimit"
	"doriterm-relay/internal/store"
	"doriterm-relay/internal/wire"
)

type testEnv struct {
	srv     *httptest.Server
	st      *store.Store
	wsBase  string
	origin  string
}

func newTestEnv(t *testing.T, mutate func(*config.Config)) *testEnv {
	t.Helper()
	cfg := config.Default()
	cfg.DBPath = filepath.Join(t.TempDir(), "relay.db")
	cfg.AuthTimeout = 2 * time.Second
	cfg.PendingTimeout = 2 * time.Second
	cfg.IdleTimeout = 5 * time.Second
	if mutate != nil {
		mutate(&cfg)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	lim := ratelimit.New(cfg.DisableRateLimits)
	h := hub.New(cfg, st, lim)
	s := New(cfg, st, lim, h)
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(func() {
		ts.Close()
		_ = st.Close()
	})
	origin, err := wire.NormalizeRelayOrigin(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	wsBase := strings.Replace(ts.URL, "http://", "ws://", 1)
	return &testEnv{srv: ts, st: st, wsBase: wsBase, origin: origin}
}

func dialAuthHost(t *testing.T, env *testEnv, pub ed25519.PublicKey, priv ed25519.PrivateKey, query string) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	hostID := wire.HostIDOf(pub)
	u := env.wsBase + "/v1/host/" + hostID + query
	ws, _, err := websocket.Dial(ctx, u, nil)
	if err != nil {
		t.Fatalf("dial host failed: %v", err)
	}
	typ, challenge, err := ws.Read(ctx)
	if err != nil || typ != websocket.MessageBinary || len(challenge) != wire.ChallengeBytes {
		t.Fatalf("read challenge failed: typ=%v len=%d err=%v", typ, len(challenge), err)
	}
	sig := ed25519.Sign(priv, wire.AuthMessage(env.origin, hostID, challenge))
	answer := append(append([]byte(nil), pub...), sig...)
	if err := ws.Write(ctx, websocket.MessageBinary, answer); err != nil {
		t.Fatalf("write auth answer failed: %v", err)
	}
	// Ping/pong confirms auth succeeded and the room is live.
	if err := ws.Write(ctx, websocket.MessageText, []byte(wire.PingText)); err != nil {
		t.Fatalf("write ping failed: %v", err)
	}
	typ, pong, err := ws.Read(ctx)
	if err != nil || typ != websocket.MessageText || string(pong) != wire.PongText {
		t.Fatalf("expected pong, got typ=%v data=%q err=%v", typ, string(pong), err)
	}
	return ws
}

func readCloseCode(t *testing.T, ws *websocket.Conn) uint16 {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for {
		_, _, err := ws.Read(ctx)
		if err != nil {
			var ce websocket.CloseError
			if errors.As(err, &ce) {
				return uint16(ce.Code)
			}
			t.Fatalf("expected CloseError, got %v", err)
		}
	}
}

func TestHealthzAndOfflineClient(t *testing.T) {
	env := newTestEnv(t, nil)

	resp, err := http.Get(env.srv.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("healthz status = %d", resp.StatusCode)
	}
	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body["ok"] != true || body["passes"] != "off" {
		t.Fatalf("unexpected healthz body: %+v", body)
	}

	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	hostID := wire.HostIDOf(pub)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, env.wsBase+"/v1/client/"+hostID, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	if code := readCloseCode(t, ws); code != wire.CloseHostOffline {
		t.Fatalf("offline client got close %d, want %d", code, wire.CloseHostOffline)
	}
}

func TestEndToEndDataCreditBatchAndReplace(t *testing.T) {
	env := newTestEnv(t, nil)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	hostID := wire.HostIDOf(pub)

	hostWS := dialAuthHost(t, env, pub, priv, "?credit=1&batch=1")
	defer hostWS.CloseNow()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	clientWS, _, err := websocket.Dial(ctx, env.wsBase+"/v1/client/"+hostID+"?credit=1", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer clientWS.CloseNow()

	// Client receives initial `c:0` credit handshake.
	typ, msg, err := clientWS.Read(ctx)
	if err != nil || typ != websocket.MessageText || string(msg) != "c:0" {
		t.Fatalf("client expected c:0, got typ=%v msg=%q err=%v", typ, string(msg), err)
	}

	// Host receives OPEN then CREDIT(0).
	_, openRaw, err := hostWS.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	openFrame, err := wire.DecodeMux(openRaw)
	if err != nil || openFrame.Type != wire.MuxOpen || openFrame.SessionID == 0 {
		t.Fatalf("expected OPEN, got %+v err=%v", openFrame, err)
	}
	sid := openFrame.SessionID

	_, credRaw, err := hostWS.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	credFrame, err := wire.DecodeMux(credRaw)
	if err != nil || credFrame.Type != wire.MuxCredit || credFrame.SessionID != sid || credFrame.Credit != 0 {
		t.Fatalf("expected CREDIT(0), got %+v err=%v", credFrame, err)
	}

	// Client sends binary payload -> Host receives DATA.
	payload := []byte("noise-handshake-msg-1")
	if err := clientWS.Write(ctx, websocket.MessageBinary, payload); err != nil {
		t.Fatal(err)
	}
	_, dataRaw, err := hostWS.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	df, err := wire.DecodeMux(dataRaw)
	if err != nil || df.Type != wire.MuxData || df.SessionID != sid || !bytes.Equal(df.Payload, payload) {
		t.Fatalf("unexpected DATA on host: %+v err=%v", df, err)
	}

	// Host replies via BATCH carrying DATA + CREDIT.
	reply := []byte("noise-handshake-msg-2")
	batch, err := wire.EncodeBatch([][]byte{
		wire.EncodeData(sid, reply),
		wire.EncodeCredit(sid, uint32(len(payload))),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := hostWS.Write(ctx, websocket.MessageBinary, batch); err != nil {
		t.Fatal(err)
	}

	// Client gets reply binary + credit text `c:<len(payload)>`.
	typ, gotReply, err := clientWS.Read(ctx)
	if err != nil || typ != websocket.MessageBinary || !bytes.Equal(gotReply, reply) {
		t.Fatalf("client reply mismatch: typ=%v data=%q err=%v", typ, string(gotReply), err)
	}
	typ, gotCredit, err := clientWS.Read(ctx)
	if err != nil || typ != websocket.MessageText || string(gotCredit) != wire.EncodeCreditText(uint32(len(payload))) {
		t.Fatalf("client credit mismatch: typ=%v data=%q err=%v", typ, string(gotCredit), err)
	}

	// Client acks received bytes -> Host receives CREDIT.
	if err := clientWS.Write(ctx, websocket.MessageText, []byte("a:21")); err != nil {
		t.Fatal(err)
	}
	_, hostCredRaw, err := hostWS.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	hc, err := wire.DecodeMux(hostCredRaw)
	if err != nil || hc.Type != wire.MuxCredit || hc.Credit != 21 {
		t.Fatalf("expected host CREDIT 21, got %+v err=%v", hc, err)
	}

	// Second uplink replaces first -> old uplink gets 4409, old client gets 4404.
	hostWS2 := dialAuthHost(t, env, pub, priv, "?credit=1")
	defer hostWS2.CloseNow()

	if code := readCloseCode(t, hostWS); code != wire.CloseUplinkReplaced {
		t.Fatalf("old uplink got %d, want 4409", code)
	}
	if code := readCloseCode(t, clientWS); code != wire.CloseHostOffline {
		t.Fatalf("old client got %d, want 4404", code)
	}
}

func TestPairSlotAndRestore(t *testing.T) {
	env := newTestEnv(t, nil)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	hostID := wire.HostIDOf(pub)
	hostWS := dialAuthHost(t, env, pub, priv, "")
	defer hostWS.CloseNow()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Build 107B signed PAIR_SLOT frame.
	noisePub := bytes.Repeat([]byte{0x11}, 32)
	slotSig := bytes.Repeat([]byte{0x22}, 64)
	exp := uint64(time.Now().Add(10 * time.Minute).UnixMilli())
	payload := make([]byte, 107)
	copy(payload[0:3], "K7Q")
	copy(payload[3:35], noisePub)
	for i := 0; i < 8; i++ {
		payload[35+i] = byte(exp >> (56 - 8*i))
	}
	copy(payload[43:107], slotSig)
	frame := make([]byte, wire.MuxHeaderBytes+len(payload))
	frame[0] = byte(wire.MuxPairSlot)
	copy(frame[wire.MuxHeaderBytes:], payload)

	if err := hostWS.Write(ctx, websocket.MessageBinary, frame); err != nil {
		t.Fatal(err)
	}
	_, ackRaw, err := hostWS.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ackFrame, err := wire.DecodeMux(ackRaw)
	if err != nil || ackFrame.Type != wire.MuxPairSlotAck || len(ackFrame.Payload) != 4 || ackFrame.Payload[0] != 0 || string(ackFrame.Payload[1:]) != "K7Q" {
		t.Fatalf("unexpected PAIR_SLOT_ACK: %+v err=%v", ackFrame, err)
	}

	// HTTP lookup returns signed record + CORS.
	resp, err := http.Get(env.srv.URL + "/v1/pair/K7Q")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("pair lookup status=%d cors=%q", resp.StatusCode, resp.Header.Get("Access-Control-Allow-Origin"))
	}
	var rec pairLookupResponse
	if err := json.NewDecoder(resp.Body).Decode(&rec); err != nil {
		t.Fatal(err)
	}
	if rec.HostID != hostID || rec.NoiseStaticPub != base64.RawURLEncoding.EncodeToString(noisePub) || rec.ExpiresAt == nil || *rec.ExpiresAt != exp {
		t.Fatalf("unexpected pair lookup record: %+v", rec)
	}

	// Client connects with ?pair=K7Q -> Host sees OPEN with PairSlot "K7Q".
	pairClient, _, err := websocket.Dial(ctx, env.wsBase+"/v1/client/"+hostID+"?pair=K7Q", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer pairClient.CloseNow()
	_, openRaw, err := hostWS.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	of, err := wire.DecodeMux(openRaw)
	if err != nil || of.Type != wire.MuxOpen || of.PairSlot != "K7Q" {
		t.Fatalf("expected pair OPEN K7Q, got %+v err=%v", of, err)
	}

	// Client connects to /v1/restore/<hostId> -> Host sees Restore OPEN (0x01).
	restoreClient, _, err := websocket.Dial(ctx, env.wsBase+"/v1/restore/"+hostID, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer restoreClient.CloseNow()
	_, restoreRaw, err := hostWS.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	rf, err := wire.DecodeMux(restoreRaw)
	if err != nil || rf.Type != wire.MuxOpen || !rf.Restore {
		t.Fatalf("expected restore OPEN, got %+v err=%v", rf, err)
	}
}

func TestAllowlistRejectsUnknownHost(t *testing.T) {
	pubAllowed, privAllowed, _ := ed25519.GenerateKey(rand.Reader)
	pubBlocked, privBlocked, _ := ed25519.GenerateKey(rand.Reader)
	allowedID := wire.HostIDOf(pubAllowed)

	env := newTestEnv(t, func(cfg *config.Config) {
		cfg.RequireAllowlist = true
		cfg.AllowedHosts = []string{allowedID}
	})

	// Allowed host succeeds.
	wsOK := dialAuthHost(t, env, pubAllowed, privAllowed, "")
	wsOK.CloseNow()

	// Blocked host gets 4403 after challenge answer.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	blockedID := wire.HostIDOf(pubBlocked)
	wsBad, _, err := websocket.Dial(ctx, env.wsBase+"/v1/host/"+blockedID, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer wsBad.CloseNow()
	_, challenge, err := wsBad.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sig := ed25519.Sign(privBlocked, wire.AuthMessage(env.origin, blockedID, challenge))
	answer := append(append([]byte(nil), pubBlocked...), sig...)
	if err := wsBad.Write(ctx, websocket.MessageBinary, answer); err != nil {
		t.Fatal(err)
	}
	if code := readCloseCode(t, wsBad); code != wire.CloseRelayAuthFailed {
		t.Fatalf("blocked host got %d, want 4403", code)
	}
}
