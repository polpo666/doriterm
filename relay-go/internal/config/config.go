package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"doriterm-relay/internal/wire"
)

var buildVersion = "1.0.0"

type Config struct {
	ListenAddr        string
	PublicOrigin      string
	DBPath            string
	Version           string
	AuthTimeout       time.Duration
	PendingTimeout    time.Duration
	IdleTimeout       time.Duration
	TrustProxyHeaders bool
	DisableRateLimits bool
	RequireAllowlist  bool
	AllowedHosts      []string
}

func Default() Config {
	return Config{
		ListenAddr:        ":8080",
		DBPath:            "relay.db",
		Version:           buildVersion,
		AuthTimeout:       10 * time.Second,
		PendingTimeout:    10 * time.Second,
		IdleTimeout:       90 * time.Second,
		TrustProxyHeaders: true,
	}
}

// ApplyEnv overrides fields from standard environment variables when set.
func (c *Config) ApplyEnv() error {
	if v := strings.TrimSpace(os.Getenv("RELAY_LISTEN")); v != "" {
		c.ListenAddr = v
	}
	if v := strings.TrimSpace(os.Getenv("RELAY_PUBLIC_ORIGIN")); v != "" {
		c.PublicOrigin = v
	}
	if v := strings.TrimSpace(os.Getenv("RELAY_DB_PATH")); v != "" {
		c.DBPath = v
	}
	if v := strings.TrimSpace(os.Getenv("RELAY_VERSION")); v != "" {
		c.Version = v
	}
	if v := strings.TrimSpace(os.Getenv("AUTH_TIMEOUT_MS")); v != "" {
		d, err := parseMs(v)
		if err != nil {
			return fmt.Errorf("AUTH_TIMEOUT_MS: %w", err)
		}
		c.AuthTimeout = d
	}
	if v := strings.TrimSpace(os.Getenv("PENDING_TIMEOUT_MS")); v != "" {
		d, err := parseMs(v)
		if err != nil {
			return fmt.Errorf("PENDING_TIMEOUT_MS: %w", err)
		}
		c.PendingTimeout = d
	}
	if v := strings.TrimSpace(os.Getenv("IDLE_TIMEOUT_MS")); v != "" {
		d, err := parseMs(v)
		if err != nil {
			return fmt.Errorf("IDLE_TIMEOUT_MS: %w", err)
		}
		c.IdleTimeout = d
	}
	if v := strings.TrimSpace(os.Getenv("RELAY_ALLOWED_HOSTS")); v != "" {
		c.AllowedHosts = splitCSV(v)
	}
	if v := strings.TrimSpace(os.Getenv("RELAY_REQUIRE_ALLOWLIST")); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return fmt.Errorf("RELAY_REQUIRE_ALLOWLIST: %w", err)
		}
		c.RequireAllowlist = b
	}
	if v := strings.TrimSpace(os.Getenv("RELAY_DISABLE_RATE_LIMITS")); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return fmt.Errorf("RELAY_DISABLE_RATE_LIMITS: %w", err)
		}
		c.DisableRateLimits = b
	}
	if v := strings.TrimSpace(os.Getenv("RELAY_TRUST_PROXY")); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return fmt.Errorf("RELAY_TRUST_PROXY: %w", err)
		}
		c.TrustProxyHeaders = b
	}
	return nil
}

// Validate checks configuration values and normalizes PublicOrigin if set.
func (c *Config) Validate() error {
	if c.PublicOrigin != "" {
		norm, err := wire.NormalizeRelayOrigin(c.PublicOrigin)
		if err != nil {
			return fmt.Errorf("public origin %q: %w", c.PublicOrigin, err)
		}
		c.PublicOrigin = norm
	}
	if c.AuthTimeout <= 0 {
		return fmt.Errorf("auth timeout must be positive")
	}
	if c.PendingTimeout <= 0 {
		return fmt.Errorf("pending timeout must be positive")
	}
	if c.IdleTimeout <= 0 {
		return fmt.Errorf("idle timeout must be positive")
	}
	for _, id := range c.AllowedHosts {
		if !wire.IsValidHostID(id) {
			return fmt.Errorf("invalid hostId in allowed hosts: %q", id)
		}
	}
	return nil
}

func parseMs(raw string) (time.Duration, error) {
	ms, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || ms <= 0 {
		return 0, fmt.Errorf("must be a positive integer of milliseconds, got %q", raw)
	}
	return time.Duration(ms) * time.Millisecond, nil
}

func splitCSV(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	return out
}
