// Package auth provides password hashing and API key helpers.
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

const (
	minPasswordLength = 8

	argonMemory  uint32 = 65536
	argonTime    uint32 = 3
	argonThreads uint8  = 4
	argonSaltLen        = 16
	argonKeyLen  uint32 = 32
)

var (
	// ErrPasswordTooShort is returned when a password is empty or shorter than 8 characters.
	ErrPasswordTooShort = errors.New("auth: password must be at least 8 characters")
	// ErrInvalidHash is returned when an encoded password hash is malformed.
	ErrInvalidHash = errors.New("auth: invalid password hash format")
	// ErrIncompatibleVersion is returned when an encoded hash uses an unsupported Argon2 version.
	ErrIncompatibleVersion = errors.New("auth: incompatible argon2 version")
)

// HashPassword hashes password with Argon2id and encodes the result in PHC string format.
func HashPassword(password string) (string, error) {
	if utf8.RuneCountInString(password) < minPasswordLength {
		return "", ErrPasswordTooShort
	}

	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("auth: generate password salt: %w", err)
	}

	hash := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf(
		"$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		argonMemory,
		argonTime,
		argonThreads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(hash),
	), nil
}

// VerifyPassword checks password against an Argon2id PHC-encoded hash in constant time.
func VerifyPassword(password, encoded string) (bool, error) {
	memory, iterations, threads, salt, expectedHash, err := parsePHC(encoded)
	if err != nil {
		return false, err
	}

	keyLen := len(expectedHash)
	if keyLen == 0 || keyLen > math.MaxUint32 {
		return false, ErrInvalidHash
	}

	actualHash := argon2.IDKey([]byte(password), salt, iterations, memory, threads, uint32(keyLen))
	return subtle.ConstantTimeCompare(actualHash, expectedHash) == 1, nil
}

func parsePHC(encoded string) (memory, iterations uint32, threads uint8, salt, hash []byte, err error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return 0, 0, 0, nil, nil, ErrInvalidHash
	}

	versionStr, ok := strings.CutPrefix(parts[2], "v=")
	if !ok {
		return 0, 0, 0, nil, nil, ErrInvalidHash
	}
	version, err := strconv.Atoi(versionStr)
	if err != nil {
		return 0, 0, 0, nil, nil, ErrInvalidHash
	}
	if version != argon2.Version {
		return 0, 0, 0, nil, nil, ErrIncompatibleVersion
	}

	params := strings.Split(parts[3], ",")
	if len(params) != 3 {
		return 0, 0, 0, nil, nil, ErrInvalidHash
	}

	memStr, ok := strings.CutPrefix(params[0], "m=")
	if !ok {
		return 0, 0, 0, nil, nil, ErrInvalidHash
	}
	memVal, err := strconv.ParseUint(memStr, 10, 32)
	if err != nil || memVal == 0 {
		return 0, 0, 0, nil, nil, ErrInvalidHash
	}

	timeStr, ok := strings.CutPrefix(params[1], "t=")
	if !ok {
		return 0, 0, 0, nil, nil, ErrInvalidHash
	}
	timeVal, err := strconv.ParseUint(timeStr, 10, 32)
	if err != nil || timeVal == 0 {
		return 0, 0, 0, nil, nil, ErrInvalidHash
	}

	threadsStr, ok := strings.CutPrefix(params[2], "p=")
	if !ok {
		return 0, 0, 0, nil, nil, ErrInvalidHash
	}
	threadsVal, err := strconv.ParseUint(threadsStr, 10, 8)
	if err != nil || threadsVal == 0 {
		return 0, 0, 0, nil, nil, ErrInvalidHash
	}

	salt, err = base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) == 0 {
		return 0, 0, 0, nil, nil, ErrInvalidHash
	}

	hash, err = base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(hash) == 0 {
		return 0, 0, 0, nil, nil, ErrInvalidHash
	}

	return uint32(memVal), uint32(timeVal), uint8(threadsVal), salt, hash, nil
}
