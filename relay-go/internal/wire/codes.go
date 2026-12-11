package wire

// WebSocket close codes defined by the Doriterm transport contract.
const (
	CloseNormal          uint16 = 1000
	CloseGoingAway       uint16 = 1001
	CloseProtocolError   uint16 = 1002
	CloseUnsupportedData uint16 = 1003
	CloseMessageTooBig   uint16 = 1009
	CloseInternalError   uint16 = 1011

	CloseCryptoFailure      uint16 = 4400
	CloseUnknownDevice      uint16 = 4401
	CloseRelayProtocolError uint16 = 4402
	CloseRelayAuthFailed    uint16 = 4403
	CloseHostOffline        uint16 = 4404
	CloseIdleTimeout        uint16 = 4408
	CloseUplinkReplaced     uint16 = 4409
	ClosePairSlotUnknown    uint16 = 4410
	CloseMeshCodeRefused    uint16 = 4411
	ClosePassRefused        uint16 = 4412
	CloseRateLimited        uint16 = 4429
)

// SendableCloseCode maps close codes to those a WebSocket endpoint may legally send.
func SendableCloseCode(code uint16) uint16 {
	if code == CloseNormal || (code >= 3000 && code <= 4999) {
		return code
	}
	return CloseNormal
}
