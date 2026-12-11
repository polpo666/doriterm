package wire

const (
	// RelayMessageCap is the maximum WebSocket message size in bytes (1 MiB).
	RelayMessageCap = 1024 * 1024
	// MuxHeaderBytes is the fixed size of `[type u8][sessionId u32 LE]`.
	MuxHeaderBytes = 5
	// MaxSessionSendBytes is the maximum DATA payload size.
	MaxSessionSendBytes = RelayMessageCap - MuxHeaderBytes

	// Session admission caps per host.
	MaxActiveSessions   = 32
	MaxPendingSessions  = 8
	PendingMaxDataBytes = 64 * 1024

	// Flow-control and credit constants.
	MaxUnackedBytes           = 4 * 1024 * 1024
	UplinkControlReserveBytes = 64 * 1024
	LightSessionBytes         = 16 * 1024
	SessionWindowBytes        = 512 * 1024
	AckIntervalBytes          = 256 * 1024
	CreditCoalesceBytes       = 64 * 1024

	// MaxSafeInteger matches JavaScript Number.MAX_SAFE_INTEGER (2^53 - 1).
	MaxSafeInteger uint64 = (1 << 53) - 1
)
