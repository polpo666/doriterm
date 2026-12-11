package wire

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base32"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

const (
	SignPubBytes    = 32
	SignatureBytes  = 64
	ChallengeBytes  = 32
	AuthAnswerBytes = SignPubBytes + SignatureBytes
	AuthContext     = "doriface-relay-v1"
)

var base32Lower = base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)

// Base32LowerNoPad encodes bytes using RFC 4648 lowercase base32 without padding.
func Base32LowerNoPad(data []byte) string {
	return base32Lower.EncodeToString(data)
}

// IsValidHostID validates `^[a-z2-7]{25}[aeimquy4]$`.
func IsValidHostID(id string) bool {
	if len(id) != 26 {
		return false
	}
	for i := 0; i < 25; i++ {
		c := id[i]
		if !((c >= 'a' && c <= 'z') || (c >= '2' && c <= '7')) {
			return false
		}
	}
	switch id[25] {
	case 'a', 'e', 'i', 'm', 'q', 'u', 'y', '4':
		return true
	default:
		return false
	}
}

// HostIDOf computes the 26-char lowercase base32 hostId from a 32-byte Ed25519 public key.
func HostIDOf(signPub []byte) string {
	sum := sha256.Sum256(signPub)
	return Base32LowerNoPad(sum[:16])
}

// NormalizeRelayOrigin turns http(s)/ws(s) URLs into `ws(s)://host[:port]` with default ports dropped.
func NormalizeRelayOrigin(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("parse relay origin: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	var secure bool
	switch scheme {
	case "https", "wss":
		secure = true
	case "http", "ws":
		secure = false
	default:
		return "", errors.New("relay URL must use http(s) or ws(s)")
	}
	if u.Host == "" {
		return "", errors.New("relay URL missing host")
	}
	host := strings.ToLower(u.Hostname())
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	port := u.Port()
	if (secure && port == "443") || (!secure && port == "80") {
		port = ""
	}
	wsScheme := "ws"
	if secure {
		wsScheme = "wss"
	}
	if port != "" {
		return wsScheme + "://" + host + ":" + port, nil
	}
	return wsScheme + "://" + host, nil
}

// AuthMessage returns `"doriface-relay-v1" || relayOrigin || hostId || challenge`.
func AuthMessage(relayOrigin, hostID string, challenge []byte) []byte {
	prefix := AuthContext + relayOrigin + hostID
	out := make([]byte, len(prefix)+len(challenge))
	copy(out, prefix)
	copy(out[len(prefix):], challenge)
	return out
}

// VerifyAuthAnswer checks the host's 96-byte answer (`signPub(32) || signature(64)`).
func VerifyAuthAnswer(relayOrigin, hostID string, challenge, answer []byte) (ed25519.PublicKey, bool) {
	if len(challenge) != ChallengeBytes || len(answer) != AuthAnswerBytes {
		return nil, false
	}
	signPub := ed25519.PublicKey(append([]byte(nil), answer[:SignPubBytes]...))
	sig := answer[SignPubBytes:]
	if HostIDOf(signPub) != hostID {
		return nil, false
	}
	msg := AuthMessage(relayOrigin, hostID, challenge)
	if !ed25519.Verify(signPub, msg, sig) {
		return nil, false
	}
	return signPub, true
}
