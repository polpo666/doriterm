package wire

import (
	"strconv"
	"strings"
)

const (
	PingText = "ping"
	PongText = "pong"
)

// ParseAck parses `a:<n>` strictly matching `^a:(0|[1-9][0-9]{0,15})$` with n <= MAX_SAFE_INTEGER.
func ParseAck(text string) (uint64, bool) {
	if !strings.HasPrefix(text, "a:") {
		return 0, false
	}
	digits := text[2:]
	if len(digits) == 0 || len(digits) > 16 {
		return 0, false
	}
	if len(digits) > 1 && digits[0] == '0' {
		return 0, false
	}
	for i := 0; i < len(digits); i++ {
		if digits[i] < '0' || digits[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseUint(digits, 10, 64)
	if err != nil || n > MaxSafeInteger {
		return 0, false
	}
	return n, true
}

// EncodeCreditText encodes relay-to-client credit text `c:<bytes>`.
func EncodeCreditText(n uint32) string {
	return "c:" + strconv.FormatUint(uint64(n), 10)
}
