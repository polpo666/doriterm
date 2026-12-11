package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"doriterm-relay/internal/config"
	"doriterm-relay/internal/hub"
	"doriterm-relay/internal/ratelimit"
	"doriterm-relay/internal/server"
	"doriterm-relay/internal/store"
	"doriterm-relay/internal/wire"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "allow-host" {
		if err := runAllowHostCLI(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
		return
	}

	if err := runServer(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func runServer(args []string) error {
	cfg := config.Default()
	if err := cfg.ApplyEnv(); err != nil {
		return err
	}

	fs := flag.NewFlagSet("doriterm-relay", flag.ContinueOnError)
	var allowedCSV string
	fs.StringVar(&cfg.ListenAddr, "listen", cfg.ListenAddr, "address to listen on (e.g. :8080 or 127.0.0.1:8080)")
	fs.StringVar(&cfg.PublicOrigin, "public-origin", cfg.PublicOrigin, "external relay origin for Ed25519 auth verification (e.g. wss://relay.example.com)")
	fs.StringVar(&cfg.DBPath, "db", cfg.DBPath, "path to SQLite database file")
	fs.StringVar(&cfg.Version, "version", cfg.Version, "version reported on /healthz")
	fs.DurationVar(&cfg.AuthTimeout, "auth-timeout", cfg.AuthTimeout, "host challenge auth timeout")
	fs.DurationVar(&cfg.PendingTimeout, "pending-timeout", cfg.PendingTimeout, "pending client session timeout")
	fs.DurationVar(&cfg.IdleTimeout, "idle-timeout", cfg.IdleTimeout, "idle WebSocket timeout")
	fs.BoolVar(&cfg.TrustProxyHeaders, "trust-proxy", cfg.TrustProxyHeaders, "trust X-Forwarded-Proto/Host/For and X-Real-IP headers")
	fs.BoolVar(&cfg.DisableRateLimits, "disable-rate-limits", cfg.DisableRateLimits, "disable rate limiting (useful for private LAN/VPN use)")
	fs.BoolVar(&cfg.RequireAllowlist, "require-allowlist", cfg.RequireAllowlist, "only allow hosts in --allow-hosts or SQLite allowed_hosts table")
	fs.StringVar(&allowedCSV, "allow-hosts", strings.Join(cfg.AllowedHosts, ","), "comma-separated static hostId allowlist")

	if err := fs.Parse(args); err != nil {
		return err
	}
	if allowedCSV != "" {
		cfg.AllowedHosts = nil
		for _, part := range strings.Split(allowedCSV, ",") {
			if s := strings.TrimSpace(part); s != "" {
				cfg.AllowedHosts = append(cfg.AllowedHosts, s)
			}
		}
	}
	if err := cfg.Validate(); err != nil {
		return err
	}

	st, err := store.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer st.Close()

	lim := ratelimit.New(cfg.DisableRateLimits)
	h := hub.New(cfg, st, lim)
	srv := server.New(cfg, st, lim, h)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go h.StartMaintenance(ctx)

	ln, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", cfg.ListenAddr, err)
	}

	httpSrv := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		slog.Info(
			"doriterm-relay listening",
			"addr", ln.Addr().String(),
			"publicOrigin", cfg.PublicOrigin,
			"db", cfg.DBPath,
			"requireAllowlist", cfg.RequireAllowlist,
			"rateLimits", !cfg.DisableRateLimits,
		)
		if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		slog.Info("shutting down relay server")
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return httpSrv.Shutdown(shutCtx)
	}
}

func runAllowHostCLI(args []string) error {
	fs := flag.NewFlagSet("allow-host", flag.ContinueOnError)
	dbPath := "relay.db"
	if v := strings.TrimSpace(os.Getenv("RELAY_DB_PATH")); v != "" {
		dbPath = v
	}
	fs.StringVar(&dbPath, "db", dbPath, "path to SQLite database file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	rest := fs.Args()
	if len(rest) == 0 {
		return fmt.Errorf("usage: doriterm-relay allow-host [--db relay.db] <add <hostId> [note] | rm <hostId> | list>")
	}

	st, err := store.Open(dbPath)
	if err != nil {
		return err
	}
	defer st.Close()

	ctx := context.Background()
	switch rest[0] {
	case "add":
		if len(rest) < 2 {
			return fmt.Errorf("usage: allow-host add <hostId> [note]")
		}
		hostID := rest[1]
		if !wire.IsValidHostID(hostID) {
			return fmt.Errorf("invalid hostId %q", hostID)
		}
		note := ""
		if len(rest) >= 3 {
			note = strings.Join(rest[2:], " ")
		}
		if err := st.AddAllowedHost(ctx, hostID, note, time.Now().UnixMilli()); err != nil {
			return err
		}
		fmt.Printf("added allowed host %s\n", hostID)
		return nil
	case "rm":
		if len(rest) != 2 {
			return fmt.Errorf("usage: allow-host rm <hostId>")
		}
		removed, err := st.RemoveAllowedHost(ctx, rest[1])
		if err != nil {
			return err
		}
		if !removed {
			fmt.Printf("host %s not found\n", rest[1])
			return nil
		}
		fmt.Printf("removed allowed host %s\n", rest[1])
		return nil
	case "list":
		hosts, err := st.ListAllowedHosts(ctx)
		if err != nil {
			return err
		}
		if len(hosts) == 0 {
			fmt.Println("(no allowed hosts in sqlite)")
			return nil
		}
		for _, h := range hosts {
			fmt.Printf("%s\t%s\n", h.HostID, h.Note)
		}
		return nil
	default:
		return fmt.Errorf("unknown subcommand %q (expected add, rm, list)", rest[0])
	}
}
