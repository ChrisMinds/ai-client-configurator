package filetx

import (
	"crypto/rand"
	"encoding/hex"
	"time"
)

func timeNow() time.Time { return time.Now() }

func randomSuffix() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		// Fall back to a coarse suffix; this is only used to avoid overwrite.
		return "00000000"
	}
	return hex.EncodeToString(b[:])
}
