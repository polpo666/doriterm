package wire

import (
	"encoding/binary"
	"errors"
	"fmt"
)

type MuxType uint8

const (
	MuxOpen        MuxType = 1
	MuxData        MuxType = 2
	MuxClose       MuxType = 3
	MuxPairSlot    MuxType = 4
	MuxPairSlotAck MuxType = 5
	MuxCredit      MuxType = 6
	MuxPass        MuxType = 7
	MuxBatch       MuxType = 8
)

const BatchLengthBytes = 4

// ErrMux indicates a malformed mux frame or batch payload.
var ErrMux = errors.New("malformed mux frame")

type MuxFrame struct {
	Type      MuxType
	SessionID uint32
	Payload   []byte
	PairSlot  string
	Restore   bool
	CloseCode uint16
	Credit    uint32
}

func makeHeader(t MuxType, sessionID uint32, payloadLen int) []byte {
	out := make([]byte, MuxHeaderBytes+payloadLen)
	out[0] = byte(t)
	binary.LittleEndian.PutUint32(out[1:5], sessionID)
	return out
}

// EncodeOpen encodes an OPEN frame. Pass empty pairSlot for an ordinary session.
func EncodeOpen(sessionID uint32, pairSlot string) ([]byte, error) {
	if pairSlot == "" {
		return makeHeader(MuxOpen, sessionID, 0), nil
	}
	if !IsValidPairSlot(pairSlot) {
		return nil, fmt.Errorf("%w: invalid pair slot %q", ErrMux, pairSlot)
	}
	out := makeHeader(MuxOpen, sessionID, PairSlotLength)
	copy(out[MuxHeaderBytes:], pairSlot)
	return out, nil
}

// EncodeRestoreOpen encodes an OPEN frame with single payload byte 0x01 for `/v1/restore`.
func EncodeRestoreOpen(sessionID uint32) []byte {
	out := makeHeader(MuxOpen, sessionID, 1)
	out[MuxHeaderBytes] = 1
	return out
}

// EncodeData encodes a DATA frame.
func EncodeData(sessionID uint32, payload []byte) []byte {
	out := makeHeader(MuxData, sessionID, len(payload))
	copy(out[MuxHeaderBytes:], payload)
	return out
}

// EncodeClose encodes a CLOSE frame with a u16 LE close code.
func EncodeClose(sessionID uint32, code uint16) []byte {
	out := makeHeader(MuxClose, sessionID, 2)
	binary.LittleEndian.PutUint16(out[MuxHeaderBytes:], code)
	return out
}

// EncodeCredit encodes a CREDIT frame with a u32 LE byte count.
func EncodeCredit(sessionID uint32, n uint32) []byte {
	out := makeHeader(MuxCredit, sessionID, 4)
	binary.LittleEndian.PutUint32(out[MuxHeaderBytes:], n)
	return out
}

// EncodeBatch packs one or more non-batch mux frames into a single BATCH frame.
func EncodeBatch(frames [][]byte) ([]byte, error) {
	if len(frames) == 0 {
		return nil, fmt.Errorf("%w: batch requires at least one frame", ErrMux)
	}
	total := MuxHeaderBytes
	for _, f := range frames {
		if len(f) < MuxHeaderBytes {
			return nil, fmt.Errorf("%w: inner frame shorter than header", ErrMux)
		}
		if MuxType(f[0]) == MuxBatch {
			return nil, fmt.Errorf("%w: batch cannot carry batch", ErrMux)
		}
		total += BatchLengthBytes + len(f)
		if total > RelayMessageCap {
			return nil, fmt.Errorf("%w: batch exceeds message cap", ErrMux)
		}
	}
	out := makeHeader(MuxBatch, 0, total-MuxHeaderBytes)
	at := MuxHeaderBytes
	for _, f := range frames {
		binary.LittleEndian.PutUint32(out[at:at+BatchLengthBytes], uint32(len(f)))
		at += BatchLengthBytes
		copy(out[at:], f)
		at += len(f)
	}
	return out, nil
}

// DecodeMux decodes one mux frame. Payload slices share memory with data.
func DecodeMux(data []byte) (MuxFrame, error) {
	if len(data) < MuxHeaderBytes {
		return MuxFrame{}, fmt.Errorf("%w: frame length %d < %d", ErrMux, len(data), MuxHeaderBytes)
	}
	t := MuxType(data[0])
	sid := binary.LittleEndian.Uint32(data[1:5])
	rest := data[MuxHeaderBytes:]
	switch t {
	case MuxOpen:
		switch len(rest) {
		case 0:
			return MuxFrame{Type: MuxOpen, SessionID: sid}, nil
		case 1:
			if rest[0] == 1 {
				return MuxFrame{Type: MuxOpen, SessionID: sid, Restore: true}, nil
			}
			return MuxFrame{}, fmt.Errorf("%w: bad OPEN 1-byte payload", ErrMux)
		case PairSlotLength:
			slot := string(rest)
			if !IsValidPairSlot(slot) {
				return MuxFrame{}, fmt.Errorf("%w: invalid OPEN pair slot", ErrMux)
			}
			return MuxFrame{Type: MuxOpen, SessionID: sid, PairSlot: slot}, nil
		default:
			return MuxFrame{}, fmt.Errorf("%w: invalid OPEN payload length %d", ErrMux, len(rest))
		}
	case MuxData:
		return MuxFrame{Type: MuxData, SessionID: sid, Payload: rest}, nil
	case MuxClose:
		if len(rest) != 2 {
			return MuxFrame{}, fmt.Errorf("%w: CLOSE payload length %d != 2", ErrMux, len(rest))
		}
		return MuxFrame{
			Type:      MuxClose,
			SessionID: sid,
			CloseCode: binary.LittleEndian.Uint16(rest),
		}, nil
	case MuxCredit:
		if len(rest) != 4 {
			return MuxFrame{}, fmt.Errorf("%w: CREDIT payload length %d != 4", ErrMux, len(rest))
		}
		return MuxFrame{
			Type:      MuxCredit,
			SessionID: sid,
			Credit:    binary.LittleEndian.Uint32(rest),
		}, nil
	case MuxPairSlot, MuxPairSlotAck, MuxPass, MuxBatch:
		if sid != 0 {
			return MuxFrame{}, fmt.Errorf("%w: control frame type %d must use sessionId 0, got %d", ErrMux, t, sid)
		}
		return MuxFrame{Type: t, SessionID: 0, Payload: rest}, nil
	default:
		return MuxFrame{}, fmt.Errorf("%w: unknown frame type %d", ErrMux, t)
	}
}

// DecodeBatch splits a BATCH payload into its inner mux frame slices.
func DecodeBatch(payload []byte) ([][]byte, error) {
	if len(payload) == 0 {
		return nil, fmt.Errorf("%w: empty batch payload", ErrMux)
	}
	if len(payload)+MuxHeaderBytes > RelayMessageCap {
		return nil, fmt.Errorf("%w: batch exceeds message cap", ErrMux)
	}
	var frames [][]byte
	at := 0
	for at < len(payload) {
		if len(payload)-at < BatchLengthBytes {
			return nil, fmt.Errorf("%w: batch has stray bytes", ErrMux)
		}
		n := int(binary.LittleEndian.Uint32(payload[at : at+BatchLengthBytes]))
		at += BatchLengthBytes
		if n < MuxHeaderBytes {
			return nil, fmt.Errorf("%w: batch inner frame shorter than header", ErrMux)
		}
		if n > len(payload)-at {
			return nil, fmt.Errorf("%w: batch inner frame overruns payload", ErrMux)
		}
		inner := payload[at : at+n]
		if MuxType(inner[0]) == MuxBatch {
			return nil, fmt.Errorf("%w: nested batch frame", ErrMux)
		}
		frames = append(frames, inner)
		at += n
	}
	return frames, nil
}
