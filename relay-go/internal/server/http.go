package server

import (
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"

	"doriterm-relay/internal/config"
	"doriterm-relay/internal/hub"
	"doriterm-relay/internal/ratelimit"
	"doriterm-relay/internal/store"
	"doriterm-relay/internal/wire"
)

type Server struct {
	cfg     config.Config
	store   *store.Store
	limiter *ratelimit.Limiter
	hub     *hub.Hub
	mux     *http.ServeMux
}

func New(cfg config.Config, st *store.Store, lim *ratelimit.Limiter, h *hub.Hub) *Server {
	s := &Server{
		cfg:     cfg,
		store:   st,
		limiter: lim,
		hub:     h,
		mux:     http.NewServeMux(),
	}
	s.routes()
	return s
}

func (s *Server) Handler() http.Handler {
	return s.mux
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.handleHealthz)
	s.mux.HandleFunc("OPTIONS /v1/pair/{slot}", s.handlePairOptions)
	s.mux.HandleFunc("GET /v1/pair/{slot}", s.handlePairLookup)
	s.mux.HandleFunc("GET /v1/host/{hostId}", s.handleHostWS)
	s.mux.HandleFunc("GET /v1/client/{hostId}", s.handleClientWS)
	s.mux.HandleFunc("GET /v1/restore/{hostId}", s.handleRestoreWS)
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	writeCORS(w)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":      true,
		"version": s.cfg.Version,
		"passes":  "off",
	})
}

func (s *Server) handlePairOptions(w http.ResponseWriter, r *http.Request) {
	writeCORS(w)
	w.WriteHeader(http.StatusNoContent)
}

type pairLookupResponse struct {
	HostID         string  `json:"hostId"`
	NoiseStaticPub string  `json:"noiseStaticPub"`
	SignPub        string  `json:"signPub"`
	ExpiresAt      *uint64 `json:"expiresAt,omitempty"`
	SlotSig        string  `json:"slotSig,omitempty"`
}

func (s *Server) handlePairLookup(w http.ResponseWriter, r *http.Request) {
	writeCORS(w)
	w.Header().Set("Cache-Control", "no-store")

	slot := r.PathValue("slot")
	if !wire.IsValidPairSlot(slot) {
		http.Error(w, "invalid pairing slot", http.StatusBadRequest)
		return
	}
	source := ratelimit.SourceKey(r, s.cfg.TrustProxyHeaders)
	if !s.limiter.AllowPairLookup(source, slot) {
		http.Error(w, "rate limited", http.StatusTooManyRequests)
		return
	}

	rec, err := s.store.LookupPairSlot(r.Context(), slot, time.Now().UnixMilli())
	if err != nil {
		slog.Error("lookup pair slot failed", "slot", slot, "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if rec == nil {
		http.NotFound(w, r)
		return
	}

	resp := pairLookupResponse{
		HostID:         rec.HostID,
		NoiseStaticPub: base64.RawURLEncoding.EncodeToString(rec.NoiseStaticPub),
		SignPub:        base64.RawURLEncoding.EncodeToString(rec.SignPub),
	}
	if rec.HasSignature {
		exp := rec.ExpiresAt
		resp.ExpiresAt = &exp
		resp.SlotSig = base64.RawURLEncoding.EncodeToString(rec.SlotSig)
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func (s *Server) handleHostWS(w http.ResponseWriter, r *http.Request) {
	hostID := r.PathValue("hostId")
	if !wire.IsValidHostID(hostID) {
		http.Error(w, "invalid hostId", http.StatusBadRequest)
		return
	}
	relayOrigin, err := s.resolveRelayOrigin(r)
	if err != nil {
		http.Error(w, "invalid host header", http.StatusBadRequest)
		return
	}

	source := ratelimit.SourceKey(r, s.cfg.TrustProxyHeaders)
	ws, err := acceptWS(w, r)
	if err != nil {
		return
	}
	if !s.limiter.AllowUpgrade(source) {
		_ = ws.Close(websocket.StatusCode(wire.CloseRateLimited), "rate limited")
		return
	}

	q := r.URL.Query()
	opts := hub.UplinkOptions{
		Credit: q.Get("credit") == "1",
		Batch:  q.Get("batch") == "1",
		Source: source,
	}
	s.hub.ServeHost(r.Context(), ws, hostID, relayOrigin, opts)
}

func (s *Server) handleClientWS(w http.ResponseWriter, r *http.Request) {
	hostID := r.PathValue("hostId")
	if !wire.IsValidHostID(hostID) {
		http.Error(w, "invalid hostId", http.StatusBadRequest)
		return
	}

	q := r.URL.Query()
	pairSlot := q.Get("pair")
	if pairSlot != "" && !wire.IsValidPairSlot(pairSlot) {
		http.Error(w, "invalid pair slot", http.StatusBadRequest)
		return
	}

	source := ratelimit.SourceKey(r, s.cfg.TrustProxyHeaders)
	ws, err := acceptWS(w, r)
	if err != nil {
		return
	}
	if !s.limiter.AllowUpgrade(source) {
		_ = ws.Close(websocket.StatusCode(wire.CloseRateLimited), "rate limited")
		return
	}

	opts := hub.ClientOptions{
		PairSlot: pairSlot,
		Credit:   q.Get("credit") == "1",
		Source:   source,
	}
	s.hub.ServeClient(r.Context(), ws, hostID, opts)
}

func (s *Server) handleRestoreWS(w http.ResponseWriter, r *http.Request) {
	hostID := r.PathValue("hostId")
	if !wire.IsValidHostID(hostID) {
		http.Error(w, "invalid hostId", http.StatusBadRequest)
		return
	}

	source := ratelimit.SourceKey(r, s.cfg.TrustProxyHeaders)
	ws, err := acceptWS(w, r)
	if err != nil {
		return
	}
	if !s.limiter.AllowRestore(source) || !s.limiter.AllowUpgrade(source) {
		_ = ws.Close(websocket.StatusCode(wire.CloseRateLimited), "restore rate limited")
		return
	}

	q := r.URL.Query()
	opts := hub.ClientOptions{
		Restore: true,
		Credit:  q.Get("credit") == "1",
		Source:  source,
	}
	s.hub.ServeClient(r.Context(), ws, hostID, opts)
}

func (s *Server) resolveRelayOrigin(r *http.Request) (string, error) {
	if s.cfg.PublicOrigin != "" {
		return s.cfg.PublicOrigin, nil
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	} else if s.cfg.TrustProxyHeaders {
		if proto := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")); proto != "" {
			if idx := strings.IndexByte(proto, ','); idx >= 0 {
				proto = strings.TrimSpace(proto[:idx])
			}
			if strings.EqualFold(proto, "https") || strings.EqualFold(proto, "wss") {
				scheme = "https"
			}
		}
	}
	host := r.Host
	if s.cfg.TrustProxyHeaders {
		if fh := strings.TrimSpace(r.Header.Get("X-Forwarded-Host")); fh != "" {
			if idx := strings.IndexByte(fh, ','); idx >= 0 {
				fh = strings.TrimSpace(fh[:idx])
			}
			if fh != "" {
				host = fh
			}
		}
	}
	return wire.NormalizeRelayOrigin(scheme + "://" + host)
}

func acceptWS(w http.ResponseWriter, r *http.Request) (*websocket.Conn, error) {
	return websocket.Accept(w, r, &websocket.AcceptOptions{
		// Relay clients connect from browsers (web/PWA/Electron) across arbitrary origins;
		// authentication is strictly E2EE (Noise) / Ed25519 challenge.
		InsecureSkipVerify: true,
	})
}

func writeCORS(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
}
