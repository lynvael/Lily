package domain

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"
)

const recordIDPrefix = "use_"

// NewRecordID generates a record id ("use_" + UUIDv7-like identifier) using
// only the standard library.
func NewRecordID(now time.Time) (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[6:]); err != nil {
		return "", fmt.Errorf("usage: new record id: %w", err)
	}
	millis := uint64(now.UnixMilli())
	raw[0] = byte(millis >> 40)
	raw[1] = byte(millis >> 32)
	raw[2] = byte(millis >> 24)
	raw[3] = byte(millis >> 16)
	raw[4] = byte(millis >> 8)
	raw[5] = byte(millis)
	raw[6] = (raw[6] & 0x0f) | 0x70
	raw[8] = (raw[8] & 0x3f) | 0x80
	encoded := hex.EncodeToString(raw[:])
	return recordIDPrefix + encoded[0:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" + encoded[16:20] + "-" + encoded[20:32], nil
}
