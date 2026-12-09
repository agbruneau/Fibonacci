package store

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"
)

// uuidV7State maintains a monotonic 48-bit millisecond timestamp and 12-bit sequence counter
// per RFC 9562 Section 5.7 and Section 6.2 (Fixed-Length Dedicated Counter).
var uuidV7State struct {
	mu      sync.Mutex
	lastMS  int64
	lastSeq uint16
}

// NewUUIDv7 returns a canonical lowercase RFC 9562 UUIDv7 string that is strictly monotonically
// increasing in lexicographical order across sequential and concurrent calls.
func NewUUIDv7() string {
	var randBuf [10]byte
	if _, err := rand.Read(randBuf[:]); err != nil {
		// Go 1.24+ guarantees crypto/rand.Read never fails (panics internally on OS CSPRNG failure).
		panic("store: crypto/rand failed: " + err.Error())
	}

	nowMS := time.Now().UnixMilli()
	if nowMS < 0 {
		nowMS = 0
	}

	uuidV7State.mu.Lock()
	if nowMS > uuidV7State.lastMS {
		uuidV7State.lastMS = nowMS
		// Seed 12-bit counter with 11 random bits (MSB = 0) to leave >= 2048 steps before rollover.
		uuidV7State.lastSeq = (uint16(randBuf[0])<<8 | uint16(randBuf[1])) & 0x07FF
	} else {
		uuidV7State.lastSeq++
		if uuidV7State.lastSeq > 0x0FFF {
			uuidV7State.lastMS++
			uuidV7State.lastSeq = 0
		}
	}
	ms := uint64(uuidV7State.lastMS)
	seq := uuidV7State.lastSeq
	uuidV7State.mu.Unlock()

	var raw [16]byte
	// 48-bit big-endian Unix timestamp in milliseconds.
	raw[0] = byte(ms >> 40)
	raw[1] = byte(ms >> 32)
	raw[2] = byte(ms >> 24)
	raw[3] = byte(ms >> 16)
	raw[4] = byte(ms >> 8)
	raw[5] = byte(ms)

	// 4-bit version (0111 = 7) + 12-bit monotonic sequence counter (rand_a).
	raw[6] = 0x70 | byte((seq>>8)&0x0F)
	raw[7] = byte(seq & 0xFF)

	// 2-bit variant (10) + 62-bit cryptographic randomness (rand_b).
	copy(raw[8:], randBuf[2:10])
	raw[8] = (raw[8] & 0x3F) | 0x80

	return formatUUID(raw)
}

func formatUUID(raw [16]byte) string {
	var dst [36]byte
	hex.Encode(dst[0:8], raw[0:4])
	dst[8] = '-'
	hex.Encode(dst[9:13], raw[4:6])
	dst[13] = '-'
	hex.Encode(dst[14:18], raw[6:8])
	dst[18] = '-'
	hex.Encode(dst[19:23], raw[8:10])
	dst[23] = '-'
	hex.Encode(dst[24:36], raw[10:16])
	return string(dst[:])
}
