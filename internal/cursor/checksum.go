package cursor

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"math/rand"
	"strings"
	"time"
)

// GenerateChecksum produces the x-cursor-checksum header value.
// Format: base64url(obfuscated_timestamp_bytes) + machineId
func GenerateChecksum(token string) string {
	machineID := GetMachineID()
	if machineID == "" {
		machineID = hashedHex(token, "machineId")
	}

	// Node.js: Math.floor(Date.now() / 1e6) — Date.now() is ms, so /1e6 gives a slowly changing value
	tsVal := time.Now().UnixMilli() / 1_000_000

	bytes := [6]byte{
		byte((tsVal >> 40) & 255),
		byte((tsVal >> 32) & 255),
		byte((tsVal >> 24) & 255),
		byte((tsVal >> 16) & 255),
		byte((tsVal >> 8) & 255),
		byte(tsVal & 255),
	}

	obfuscated := obfuscateBytes(bytes[:])

	encoded := base64.RawURLEncoding.EncodeToString(obfuscated)

	return encoded + machineID
}

// obfuscateBytes applies XOR obfuscation matching the Node.js implementation.
func obfuscateBytes(b []byte) []byte {
	out := make([]byte, len(b))
	t := byte(165)
	for i := 0; i < len(b); i++ {
		out[i] = (b[i] ^ t) + byte(i%256)
		t = out[i]
	}
	return out
}

// HashedHex returns SHA256 hex digest of input+salt.
func HashedHex(input, salt string) string {
	return hashedHex(input, salt)
}

func hashedHex(input, salt string) string {
	h := sha256.Sum256([]byte(input + salt))
	return fmt.Sprintf("%x", h[:])
}

// StripToken strips the URL-encoded or plain userId:: prefix from an auth token.
func StripToken(token string) string {
	// Normalize URL-encoded separator to plain form
	normalized := strings.ReplaceAll(token, "%3A%3A", "::")
	if _, after, ok := strings.Cut(normalized, "::"); ok {
		return after
	}
	return token
}

// PickRandomKey splits a comma-separated key list and returns a random one.
func PickRandomKey(bearer string) string {
	keys := strings.Split(bearer, ",")
	if len(keys) == 0 {
		return bearer
	}
	return strings.TrimSpace(keys[rand.Intn(len(keys))])
}
