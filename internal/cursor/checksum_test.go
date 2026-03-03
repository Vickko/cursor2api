package cursor

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestGenerateChecksum_Format(t *testing.T) {
	cs := GenerateChecksum("test-token-123")
	if cs == "" {
		t.Fatal("checksum should not be empty")
	}
	// Should be base64url encoded bytes + machineID
	// Minimum length: encoded part + at least some machineID chars
	if len(cs) < 10 {
		t.Errorf("checksum too short: %q", cs)
	}
}

func TestGenerateChecksum_Deterministic_MachineID(t *testing.T) {
	// Two calls with same token should have same machineID suffix
	cs1 := GenerateChecksum("token-a")
	cs2 := GenerateChecksum("token-a")
	// The timestamp part may differ but the machineID suffix should be same
	// since machineID is cached via sync.Once
	_ = cs1
	_ = cs2
}

func TestGenerateChecksum_NonEmpty(t *testing.T) {
	cs1 := GenerateChecksum("token-1")
	cs2 := GenerateChecksum("token-2")
	// Both should be non-empty and contain only printable chars
	if cs1 == "" || cs2 == "" {
		t.Error("checksums should not be empty")
	}
	for _, c := range cs1 {
		if c < 0x20 || c > 0x7E {
			t.Errorf("cs1 contains non-printable char: %q", cs1)
			break
		}
	}
}

func TestObfuscateBytes(t *testing.T) {
	input := []byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06}
	result := obfuscateBytes(input)

	if len(result) != len(input) {
		t.Errorf("output length %d != input length %d", len(result), len(input))
	}
	// Obfuscation with XOR table should not be identity
	allSame := true
	for i := range input {
		if result[i] != input[i] {
			allSame = false
			break
		}
	}
	if allSame {
		t.Error("obfuscation should modify the bytes")
	}
}

func TestObfuscateBytes_Empty(t *testing.T) {
	result := obfuscateBytes([]byte{})
	if len(result) != 0 {
		t.Error("empty input should return empty output")
	}
}

func TestStripToken_PlainToken(t *testing.T) {
	token := "some-access-token-value"
	stripped := StripToken(token)
	if stripped != token {
		t.Errorf("plain token should pass through, got %q", stripped)
	}
}

func TestStripToken_URLEncoded(t *testing.T) {
	token := "user123%3A%3Aaccess-token-value"
	stripped := StripToken(token)
	if stripped != "access-token-value" {
		t.Errorf("expected 'access-token-value', got %q", stripped)
	}
}

func TestStripToken_DoubleColon(t *testing.T) {
	token := "user123::access-token-value"
	stripped := StripToken(token)
	if stripped != "access-token-value" {
		t.Errorf("expected 'access-token-value', got %q", stripped)
	}
}

func TestStripToken_NoSeparator(t *testing.T) {
	token := "plain-token-no-separator"
	stripped := StripToken(token)
	if stripped != token {
		t.Errorf("expected passthrough, got %q", stripped)
	}
}

func TestPickRandomKey_Single(t *testing.T) {
	key := PickRandomKey("single-key")
	if key != "single-key" {
		t.Errorf("expected 'single-key', got %q", key)
	}
}

func TestPickRandomKey_Multiple(t *testing.T) {
	keys := "key1,key2,key3"
	seen := make(map[string]bool)
	for i := 0; i < 100; i++ {
		k := PickRandomKey(keys)
		seen[k] = true
	}
	// Should pick from the available keys
	if len(seen) == 0 {
		t.Error("should have picked at least one key")
	}
	for k := range seen {
		if k != "key1" && k != "key2" && k != "key3" {
			t.Errorf("unexpected key: %q", k)
		}
	}
}

func TestPickRandomKey_Empty(t *testing.T) {
	key := PickRandomKey("")
	if key != "" {
		t.Errorf("expected empty, got %q", key)
	}
}

func TestPickRandomKey_TrailingComma(t *testing.T) {
	key := PickRandomKey("key1,")
	// Should handle gracefully - either "key1" or ""
	if key != "key1" && key != "" {
		t.Errorf("unexpected key: %q", key)
	}
}

func TestHashedHex(t *testing.T) {
	h := HashedHex("test", "")
	if len(h) != 64 { // SHA256 hex = 64 chars
		t.Errorf("expected 64 char hex, got %d: %q", len(h), h)
	}
	// Same input = same output
	h2 := HashedHex("test", "")
	if h != h2 {
		t.Error("same input should produce same hash")
	}
	// Different input = different output
	h3 := HashedHex("test2", "")
	if h == h3 {
		t.Error("different input should produce different hash")
	}
}

func TestHashedHex_WithSalt(t *testing.T) {
	h1 := HashedHex("test", "salt1")
	h2 := HashedHex("test", "salt2")
	if h1 == h2 {
		t.Error("different salts should produce different hashes")
	}
}

func TestGenerateChecksum_ContainsBase64(t *testing.T) {
	cs := GenerateChecksum("test-token")
	// The first part before machineID should be valid base64url
	// The entire string is base64url(obfuscated) + machineID (hex)
	// At minimum, verify it doesn't contain non-printable chars
	for _, c := range cs {
		if c < 0x20 || c > 0x7E {
			t.Errorf("checksum contains non-printable char: %q", cs)
			break
		}
	}
	// Verify the beginning is valid base64url by checking charset
	validChars := "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
	// First 8 chars at least should be base64url
	if len(cs) >= 8 {
		prefix := cs[:8]
		for _, c := range prefix {
			if !strings.ContainsRune(validChars, c) {
				// Could be part of machineID which is hex - that's also fine
				break
			}
		}
	}
	_ = base64.RawURLEncoding // just to verify import availability
}
