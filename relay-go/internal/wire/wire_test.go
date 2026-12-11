package wire

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"testing"
)

func TestBase32AndHostID(t *testing.T) {
	vectors := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"f", "my"},
		{"fo", "mzxq"},
		{"foo", "mzxw6"},
		{"foob", "mzxw6yq"},
		{"fooba", "mzxw6ytb"},
		{"foobar", "mzxw6ytboi"},
	}
	for _, tc := range vectors {
		if got := Base32LowerNoPad([]byte(tc.in)); got != tc.want {
			t.Errorf("Base32LowerNoPad(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	for i := 0; i < 32; i++ {
		pub, _, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		id := HostIDOf(pub)
		if !IsValidHostID(id) {
			t.Fatalf("generated hostId %q rejected by IsValidHostID", id)
		}
	}
	if IsValidHostID("aaaaaaaaaaaaaaaaaaaaaaaaab") {
		t.Error("non-zero padding trailing char should be rejected")
	}
	if !IsValidHostID("aaaaaaaaaaaaaaaaaaaaaaaaaa") {
		t.Error("valid hostId should pass")
	}
}

func TestNormalizeRelayOrigin(t *testing.T) {
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"https://relay-doriface.omo.dev", "wss://relay-doriface.omo.dev", false},
		{"wss://relay-doriface.omo.dev:443/v1/host/x", "wss://relay-doriface.omo.dev", false},
		{"http://127.0.0.1:8787/v1/host/x", "ws://127.0.0.1:8787", false},
		{"http://example.com:80", "ws://example.com", false},
		{"wss://relay.example.com:8443/path", "wss://relay.example.com:8443", false},
		{"ftp://relay.example", "", true},
	}
	for _, tc := range cases {
		got, err := NormalizeRelayOrigin(tc.in)
		if (err != nil) != tc.wantErr {
			t.Errorf("NormalizeRelayOrigin(%q) err=%v wantErr=%v", tc.in, err, tc.wantErr)
			continue
		}
		if got != tc.want {
			t.Errorf("NormalizeRelayOrigin(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestAuthVerify(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	hostID := HostIDOf(pub)
	origin := "wss://relay.example.com"
	challenge := bytes.Repeat([]byte{7}, ChallengeBytes)

	msg := AuthMessage(origin, hostID, challenge)
	sig := ed25519.Sign(priv, msg)
	answer := append(append([]byte(nil), pub...), sig...)

	gotPub, ok := VerifyAuthAnswer(origin, hostID, challenge, answer)
	if !ok || !bytes.Equal(gotPub, pub) {
		t.Fatal("expected valid auth answer to verify")
	}

	if _, ok := VerifyAuthAnswer("wss://other.example.com", hostID, challenge, answer); ok {
		t.Error("wrong origin must fail verification")
	}
	badAnswer := append([]byte(nil), answer...)
	badAnswer[len(badAnswer)-1] ^= 0xff
	if _, ok := VerifyAuthAnswer(origin, hostID, challenge, badAnswer); ok {
		t.Error("tampered signature must fail verification")
	}
}

func TestMuxRoundTripAndBatch(t *testing.T) {
	open, err := EncodeOpen(0x01020304, "")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(open, []byte{1, 4, 3, 2, 1}) {
		t.Fatalf("unexpected open bytes: %v", open)
	}
	f, err := DecodeMux(open)
	if err != nil || f.Type != MuxOpen || f.SessionID != 0x01020304 || f.PairSlot != "" || f.Restore {
		t.Fatalf("unexpected decoded open: %+v, err=%v", f, err)
	}

	pairOpen, err := EncodeOpen(7, "AB3")
	if err != nil {
		t.Fatal(err)
	}
	f, err = DecodeMux(pairOpen)
	if err != nil || f.PairSlot != "AB3" {
		t.Fatalf("unexpected pair open: %+v, err=%v", f, err)
	}

	restoreOpen := EncodeRestoreOpen(5)
	f, err = DecodeMux(restoreOpen)
	if err != nil || !f.Restore || f.SessionID != 5 {
		t.Fatalf("unexpected restore open: %+v, err=%v", f, err)
	}

	dataFrame := EncodeData(9, []byte("hello"))
	closeFrame := EncodeClose(9, CloseHostOffline)
	creditFrame := EncodeCredit(9, 65536)

	batch, err := EncodeBatch([][]byte{dataFrame, creditFrame, closeFrame})
	if err != nil {
		t.Fatal(err)
	}
	bf, err := DecodeMux(batch)
	if err != nil || bf.Type != MuxBatch {
		t.Fatalf("decode batch mux failed: %v", err)
	}
	parts, err := DecodeBatch(bf.Payload)
	if err != nil || len(parts) != 3 {
		t.Fatalf("DecodeBatch got %d parts, err=%v", len(parts), err)
	}
	if f2, err := DecodeMux(parts[2]); err != nil || f2.CloseCode != CloseHostOffline {
		t.Fatalf("unexpected inner close: %+v, err=%v", f2, err)
	}
}

func TestDecodePairSlotRequest(t *testing.T) {
	// Clear
	req, err := DecodePairSlotRequest(nil)
	if err != nil || !req.Clear {
		t.Fatalf("expected clear, got %+v err=%v", req, err)
	}
	// Unsigned (35B)
	unsigned := append([]byte("AB3"), bytes.Repeat([]byte{1}, 32)...)
	req, err = DecodePairSlotRequest(unsigned)
	if err != nil || req.Slot != "AB3" || req.HasSignature || len(req.NoiseStaticPub) != 32 {
		t.Fatalf("unexpected unsigned: %+v err=%v", req, err)
	}
	// Signed (107B)
	signed := make([]byte, 107)
	copy(signed[:3], "K7Q")
	copy(signed[3:35], bytes.Repeat([]byte{2}, 32))
	binary.BigEndian.PutUint64(signed[35:43], 1793800000123)
	copy(signed[43:107], bytes.Repeat([]byte{3}, 64))
	req, err = DecodePairSlotRequest(signed)
	if err != nil || !req.HasSignature || req.ExpiresAt != 1793800000123 || len(req.SlotSig) != 64 {
		t.Fatalf("unexpected signed: %+v err=%v", req, err)
	}
	// Bad expiry (> MAX_SAFE_INTEGER) -> ErrPairSlotMalformed with slot preserved
	binary.BigEndian.PutUint64(signed[35:43], MaxSafeInteger+1)
	req, err = DecodePairSlotRequest(signed)
	if !errors.Is(err, ErrPairSlotMalformed) || req.Slot != "K7Q" {
		t.Fatalf("expected ErrPairSlotMalformed for slot K7Q, got %+v err=%v", req, err)
	}
	// Bad slot prefix -> ErrPairSlotNoSlot
	_, err = DecodePairSlotRequest([]byte("UI"))
	if !errors.Is(err, ErrPairSlotNoSlot) {
		t.Fatalf("expected ErrPairSlotNoSlot, got %v", err)
	}
}

func TestParseAck(t *testing.T) {
	good := map[string]uint64{
		"a:0":                0,
		"a:65536":            65536,
		"a:9007199254740991": MaxSafeInteger,
	}
	for s, want := range good {
		got, ok := ParseAck(s)
		if !ok || got != want {
			t.Errorf("ParseAck(%q) = (%d, %v), want (%d, true)", s, got, ok, want)
		}
	}
	bad := []string{"a:", "a:01", "a:-1", "a:1.5", "b:1", "ping", "a:9007199254740992", "a:99999999999999999"}
	for _, s := range bad {
		if _, ok := ParseAck(s); ok {
			t.Errorf("ParseAck(%q) should fail", s)
		}
	}
}
