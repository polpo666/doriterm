package wire

import (
	"encoding/binary"
	"errors"
	"fmt"
)

const (
	PairSlotLength         = 3
	NoiseStaticPubBytes    = 32
	PairSlotExpiresBytes   = 8
	PairSlotSignatureBytes = 64

	pairSlotUnsignedBytes = PairSlotLength + NoiseStaticPubBytes
	pairSlotSignedBytes   = pairSlotUnsignedBytes + PairSlotExpiresBytes + PairSlotSignatureBytes
)

type PairSlotAckStatus uint8

const (
	PairSlotAckRegistered PairSlotAckStatus = 0
	PairSlotAckTaken      PairSlotAckStatus = 1
	PairSlotAckMalformed  PairSlotAckStatus = 2
)

var (
	// ErrPairSlotNoSlot means the payload has fewer than 3 bytes or its first 3 bytes are not a valid Crockford slot.
	// Per contract v1.9, the relay closes the uplink with 4402 because there is no slot to name in an ACK.
	ErrPairSlotNoSlot = errors.New("pair slot payload missing valid slot")
	// ErrPairSlotMalformed means the slot prefix is valid, so the relay answers PAIR_SLOT_ACK with status Malformed (2).
	ErrPairSlotMalformed = errors.New("malformed pair slot payload")
)

type PairSlotRequest struct {
	Clear          bool
	Slot           string
	NoiseStaticPub []byte
	HasSignature   bool
	ExpiresAt      uint64
	SlotSig        []byte
}

// IsValidPairSlot checks `^[0-9A-HJKMNP-TV-Z]{3}$` (Crockford base32).
func IsValidPairSlot(slot string) bool {
	if len(slot) != PairSlotLength {
		return false
	}
	for i := 0; i < PairSlotLength; i++ {
		if !isCrockfordChar(slot[i]) {
			return false
		}
	}
	return true
}

func isCrockfordChar(c byte) bool {
	switch {
	case c >= '0' && c <= '9':
		return true
	case c >= 'A' && c <= 'H':
		return true
	case c >= 'J' && c <= 'K':
		return true
	case c >= 'M' && c <= 'N':
		return true
	case c >= 'P' && c <= 'T':
		return true
	case c >= 'V' && c <= 'Z':
		return true
	default:
		return false
	}
}

// SlotOf extracts the leading 3-char Crockford slot if valid.
func SlotOf(payload []byte) (string, bool) {
	if len(payload) < PairSlotLength {
		return "", false
	}
	slot := string(payload[:PairSlotLength])
	if !IsValidPairSlot(slot) {
		return "", false
	}
	return slot, true
}

// DecodePairSlotRequest parses a PAIR_SLOT payload (0B clear, 35B unsigned, or 107B signed).
// If ErrPairSlotMalformed is returned, the returned request still carries the valid Slot for sending Malformed ACK.
func DecodePairSlotRequest(payload []byte) (PairSlotRequest, error) {
	if len(payload) == 0 {
		return PairSlotRequest{Clear: true}, nil
	}
	slot, ok := SlotOf(payload)
	if !ok {
		return PairSlotRequest{}, ErrPairSlotNoSlot
	}
	if len(payload) == pairSlotUnsignedBytes {
		return PairSlotRequest{
			Slot:           slot,
			NoiseStaticPub: append([]byte(nil), payload[PairSlotLength:]...),
		}, nil
	}
	if len(payload) != pairSlotSignedBytes {
		return PairSlotRequest{Slot: slot}, fmt.Errorf("%w: unexpected length %d", ErrPairSlotMalformed, len(payload))
	}
	expiresAt := binary.BigEndian.Uint64(payload[pairSlotUnsignedBytes : pairSlotUnsignedBytes+PairSlotExpiresBytes])
	if expiresAt > MaxSafeInteger {
		return PairSlotRequest{Slot: slot}, fmt.Errorf("%w: expiresAt exceeds MAX_SAFE_INTEGER", ErrPairSlotMalformed)
	}
	return PairSlotRequest{
		Slot:           slot,
		NoiseStaticPub: append([]byte(nil), payload[PairSlotLength:pairSlotUnsignedBytes]...),
		HasSignature:   true,
		ExpiresAt:      expiresAt,
		SlotSig:        append([]byte(nil), payload[pairSlotUnsignedBytes+PairSlotExpiresBytes:]...),
	}, nil
}

// EncodePairSlotAck encodes `PAIR_SLOT_ACK` (`status u8 || slot(3)` on sessionId 0).
func EncodePairSlotAck(slot string, status PairSlotAckStatus) ([]byte, error) {
	if !IsValidPairSlot(slot) {
		return nil, fmt.Errorf("%w: invalid pair slot %q", ErrMux, slot)
	}
	out := makeHeader(MuxPairSlotAck, 0, 1+PairSlotLength)
	out[MuxHeaderBytes] = byte(status)
	copy(out[MuxHeaderBytes+1:], slot)
	return out, nil
}
