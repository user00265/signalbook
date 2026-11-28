package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
)

const apiKeyPrefix = "sb_"

// GenerateAPIKey creates a new API key with the sb_ prefix and 256 bits of
// random entropy encoded as unpadded base64url, along with its SHA-256 hex digest.
func GenerateAPIKey() (raw string, hash string, err error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", "", fmt.Errorf("auth: generate api key: %w", err)
	}
	raw = apiKeyPrefix + base64.RawURLEncoding.EncodeToString(buf[:])
	return raw, HashAPIKey(raw), nil
}

// HashAPIKey returns the lowercase hex-encoded SHA-256 digest of a raw API key.
func HashAPIKey(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
