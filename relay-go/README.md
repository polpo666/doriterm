# doriterm-relay

A self-hosted, single-binary **Go + SQLite** relay server implementing the [Doriterm transport contract](https://github.com/sisyphuslabs/doriterm) (`v1.14` compatible).

- **Zero plaintext**: forwards opaque Noise ciphertext frames only.
- **No CGO**: uses `modernc.org/sqlite` (WAL mode) for pairing slots (`pair_slots`) and optional host allowlist (`allowed_hosts`).
- **Full core contract**:
  - `GET /healthz`
  - `GET /v1/pair/{slot}` (with CORS & v1.9 signed pairing slot records)
  - `GET /v1/host/{hostId}` (Ed25519 challenge-response, uplink replacement `4409`, `PAIR_SLOT` / `PAIR_SLOT_ACK`, `?credit=1`, `?batch=1`)
  - `GET /v1/client/{hostId}` (ordinary & `?pair=<slot>` sessions, `?credit=1`, 32 active / 8 pending admission, 4 MiB backpressure + per-session fair reserve, 512 KiB session credit coalescing)
  - `GET /v1/restore/{hostId}` (source-budgeted passkey restore route)
  - Optional static / SQLite `hostId` allowlist for private self-hosting.

## Build

```bash
go build -o doriterm-relay ./cmd/relay
```

## Build and release artifacts

The [Go Relay workflow](https://github.com/polpo666/doriterm/actions/workflows/relay-go.yml) tests and packages changes
on pull requests and pushes to `main`. Run it manually to download the same
`doriterm-relay` artifact from Actions.

The artifact contains archives for Linux and macOS, each on amd64 and arm64.
Linux archives also contain the systemd unit. Download `SHA256SUMS.txt` alongside
your archive and verify it before extraction.

```bash
grep '  doriterm-relay-1\.0\.0-linux-amd64\.tar\.gz$' SHA256SUMS.txt | shasum -a 256 --check
```

To publish, tag a tested commit on `main` with `relay-vMAJOR.MINOR.PATCH` and push the tag. The
workflow uploads the archives and `SHA256SUMS.txt` to GitHub Releases.

## Quick Start

```bash
./doriterm-relay \
  --listen 127.0.0.1:8080 \
  --public-origin wss://relay.example.com \
  --db /var/lib/doriterm-relay/relay.db
```

### Private Allowlist (Recommended for Self-Hosting)

Start with `--require-allowlist` so only your own machines can register uplinks:

```bash
# Find your hostId on the machine running doriface-host, then register it:
./doriterm-relay allow-host --db /var/lib/doriterm-relay/relay.db add <hostId> "my-mac"
./doriterm-relay allow-host --db /var/lib/doriterm-relay/relay.db list

# Run with allowlist enforced:
./doriterm-relay \
  --listen 127.0.0.1:8080 \
  --public-origin wss://relay.example.com \
  --db /var/lib/doriterm-relay/relay.db \
  --require-allowlist
```

## Configuration Flags & Environment Variables

| Flag | Env Var | Default | Description |
| --- | --- | --- | --- |
| `--listen` | `RELAY_LISTEN` | `:8080` | Bind address |
| `--public-origin` | `RELAY_PUBLIC_ORIGIN` | *(auto)* | External origin signed by hosts (e.g. `wss://relay.example.com`). **Set this explicitly behind a reverse proxy.** |
| `--db` | `RELAY_DB_PATH` | `relay.db` | SQLite database file |
| `--require-allowlist` | `RELAY_REQUIRE_ALLOWLIST` | `false` | Restrict host uplinks to `--allow-hosts` + SQLite `allowed_hosts` |
| `--allow-hosts` | `RELAY_ALLOWED_HOSTS` | *(empty)* | Comma-separated static allowed `hostId` list |
| `--disable-rate-limits` | `RELAY_DISABLE_RATE_LIMITS` | `false` | Disable per-source rate limits (for private VPN/LAN) |
| `--trust-proxy` | `RELAY_TRUST_PROXY` | `true` | Trust `X-Forwarded-Proto/Host/For` and `X-Real-IP` |
| `--auth-timeout` | `AUTH_TIMEOUT_MS` | `10s` | Challenge auth timeout (`4403`) |
| `--pending-timeout` | `PENDING_TIMEOUT_MS` | `10s` | Pending session timeout (`4408`) |
| `--idle-timeout` | `IDLE_TIMEOUT_MS` | `90s` | Idle WebSocket timeout (`4408`) |

## Reverse Proxy & Port Notes

- **Explicit `--public-origin`**: When TLS terminates at Caddy / Nginx / Cloudflare Tunnel, set `--public-origin wss://relay.example.com` so Ed25519 challenge verification matches the URL the host dialed.
- **Port 443 best-of-3 racing**: Doriterm clients dialing a default `wss://host` (port 443) race ports `443`, `8443`, and `2053`. Either:
  1. Host on an explicit non-443 port (e.g. `wss://relay.example.com:8443`), so clients open a single socket, **or**
  2. Host on `443` and configure your firewall to **REJECT (TCP RST)** ports `8443` and `2053` (rather than silently DROP), or proxy those ports too.

### Caddy Example (`deploy/Caddyfile`)

```caddyfile
relay.example.com {
    reverse_proxy 127.0.0.1:8080
}
```

### Connecting `doriface-host`

```bash
doriface-host --relay wss://relay.example.com
```
