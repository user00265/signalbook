package crypto

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/store/model"
)

const (
	// StatusActive marks the current DEK version used for new encryptions.
	StatusActive = "active"
	// StatusRetired marks a previous DEK version retained for decryption only.
	StatusRetired = "retired"

	hkdfInfoEnc  = "signalbook:enc"
	hkdfInfoBidx = "signalbook:bidx"

	versionHeaderSize = 4
	gcmNonceSize      = 12
	gcmTagSize        = 16
	blindIndexSize    = 16
)

var (
	// ErrNoActiveDEK indicates that no active data encryption key is loaded.
	ErrNoActiveDEK = errors.New("crypto: no active DEK")
	// ErrUnknownKeyVersion indicates that a ciphertext references an unknown DEK version.
	ErrUnknownKeyVersion = errors.New("crypto: unknown DEK version")
	// ErrInvalidAAD indicates that one or more required AAD components are empty.
	ErrInvalidAAD = errors.New("crypto: table, column, and row_id are required for AAD")
	// ErrInvalidCiphertext indicates a malformed or truncated ciphertext payload.
	ErrInvalidCiphertext = errors.New("crypto: invalid ciphertext")
	// ErrDecryptFailed indicates AEAD authentication or decryption failure.
	ErrDecryptFailed = errors.New("crypto: decryption failed")
)

type dekMaterial struct {
	raw     []byte
	encKey  []byte
	bidxKey []byte
}

// Keyring manages versioned data encryption keys wrapped by a KEKProvider and
// persisted in the keyring table.
type Keyring struct {
	provider KEKProvider
	db       *gorm.DB

	mu            sync.RWMutex
	deks          map[int]dekMaterial
	activeVersion int
}

// NewKeyring initializes a Keyring by loading the KEK from provider and unwrapping
// any existing DEK rows from the keyring table. It fails immediately if provider
// returns an error or an invalid key.
func NewKeyring(ctx context.Context, db *gorm.DB, provider KEKProvider) (*Keyring, error) {
	if db == nil {
		return nil, errors.New("crypto: db is nil")
	}
	if provider == nil {
		return nil, fmt.Errorf("%w: provider is nil", ErrMissingKEK)
	}

	kek, err := loadKEK(ctx, provider)
	if err != nil {
		return nil, err
	}

	kr := &Keyring{
		provider: provider,
		db:       db,
		deks:     make(map[int]dekMaterial),
	}

	var entries []model.KeyringEntry
	if err := db.WithContext(ctx).Order("version ASC").Find(&entries).Error; err != nil {
		return nil, fmt.Errorf("crypto: load keyring entries: %w", err)
	}

	for _, entry := range entries {
		mat, err := unwrapDEKMaterial(kek, entry.Version, entry.WrappedDEK)
		if err != nil {
			return nil, fmt.Errorf("crypto: unwrap DEK version %d: %w", entry.Version, err)
		}
		kr.deks[entry.Version] = mat
		if entry.Status == StatusActive {
			kr.activeVersion = entry.Version
		}
	}

	return kr, nil
}

// EnsureActiveDEK returns the active DEK version, generating and storing version 1
// if no active DEK exists yet.
func (kr *Keyring) EnsureActiveDEK(ctx context.Context) (int, error) {
	kr.mu.RLock()
	if kr.activeVersion > 0 {
		v := kr.activeVersion
		kr.mu.RUnlock()
		return v, nil
	}
	kr.mu.RUnlock()

	kr.mu.Lock()
	defer kr.mu.Unlock()

	if kr.activeVersion > 0 {
		return kr.activeVersion, nil
	}

	kek, err := loadKEK(ctx, kr.provider)
	if err != nil {
		return 0, err
	}

	// Reload from DB in case another replica created a DEK first.
	var entries []model.KeyringEntry
	if err := kr.db.WithContext(ctx).Order("version ASC").Find(&entries).Error; err != nil {
		return 0, fmt.Errorf("crypto: check keyring entries: %w", err)
	}
	for _, entry := range entries {
		if _, exists := kr.deks[entry.Version]; !exists {
			mat, err := unwrapDEKMaterial(kek, entry.Version, entry.WrappedDEK)
			if err != nil {
				return 0, fmt.Errorf("crypto: unwrap DEK version %d: %w", entry.Version, err)
			}
			kr.deks[entry.Version] = mat
		}
		if entry.Status == StatusActive {
			kr.activeVersion = entry.Version
		}
	}
	if kr.activeVersion > 0 {
		return kr.activeVersion, nil
	}

	rawDEK, err := randomBytes(keySize)
	if err != nil {
		return 0, err
	}

	const initialVersion = 1
	wrapped, err := wrapDEK(kek, initialVersion, rawDEK)
	if err != nil {
		return 0, fmt.Errorf("crypto: wrap initial DEK: %w", err)
	}

	mat, err := deriveDEKMaterial(rawDEK)
	if err != nil {
		return 0, err
	}

	entry := model.KeyringEntry{
		Version:    initialVersion,
		WrappedDEK: wrapped,
		Status:     StatusActive,
		CreatedAt:  time.Now().UTC(),
	}
	if err := kr.db.WithContext(ctx).Create(&entry).Error; err != nil {
		return 0, fmt.Errorf("crypto: insert initial DEK: %w", err)
	}

	kr.deks[initialVersion] = mat
	kr.activeVersion = initialVersion
	return initialVersion, nil
}

// RotateDEK retires any currently active DEK and creates maxVersion+1 as the new
// active DEK inside a single database transaction.
func (kr *Keyring) RotateDEK(ctx context.Context) (int, error) {
	kr.mu.Lock()
	defer kr.mu.Unlock()

	kek, err := loadKEK(ctx, kr.provider)
	if err != nil {
		return 0, err
	}

	rawDEK, err := randomBytes(keySize)
	if err != nil {
		return 0, err
	}

	mat, err := deriveDEKMaterial(rawDEK)
	if err != nil {
		return 0, err
	}

	var newVersion int
	err = kr.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var entries []model.KeyringEntry
		if err := tx.Order("version ASC").Find(&entries).Error; err != nil {
			return fmt.Errorf("crypto: list keyring entries: %w", err)
		}

		maxVersion := 0
		for _, e := range entries {
			if e.Version > maxVersion {
				maxVersion = e.Version
			}
		}
		newVersion = maxVersion + 1

		now := time.Now().UTC()
		if err := tx.Model(&model.KeyringEntry{}).
			Where("status = ?", StatusActive).
			Updates(map[string]any{
				"status":     StatusRetired,
				"rotated_at": now,
			}).Error; err != nil {
			return fmt.Errorf("crypto: retire active DEK: %w", err)
		}

		wrapped, err := wrapDEK(kek, newVersion, rawDEK)
		if err != nil {
			return fmt.Errorf("crypto: wrap rotated DEK: %w", err)
		}

		entry := model.KeyringEntry{
			Version:    newVersion,
			WrappedDEK: wrapped,
			Status:     StatusActive,
			CreatedAt:  now,
		}
		if err := tx.Create(&entry).Error; err != nil {
			return fmt.Errorf("crypto: insert rotated DEK: %w", err)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}

	kr.deks[newVersion] = mat
	kr.activeVersion = newVersion
	return newVersion, nil
}

// RewrapKEK unwraps all DEKs in the keyring table using the current KEK and re-wraps
// them with newProvider inside a single database transaction.
func (kr *Keyring) RewrapKEK(ctx context.Context, newProvider KEKProvider) error {
	if newProvider == nil {
		return fmt.Errorf("%w: new provider is nil", ErrMissingKEK)
	}

	kr.mu.Lock()
	defer kr.mu.Unlock()

	oldKEK, err := loadKEK(ctx, kr.provider)
	if err != nil {
		return fmt.Errorf("crypto: load current KEK: %w", err)
	}
	newKEK, err := loadKEK(ctx, newProvider)
	if err != nil {
		return fmt.Errorf("crypto: load new KEK: %w", err)
	}

	reloaded := make(map[int]dekMaterial)
	activeVersion := 0

	err = kr.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var entries []model.KeyringEntry
		if err := tx.Order("version ASC").Find(&entries).Error; err != nil {
			return fmt.Errorf("crypto: load keyring entries: %w", err)
		}

		for _, entry := range entries {
			mat, err := unwrapDEKMaterial(oldKEK, entry.Version, entry.WrappedDEK)
			if err != nil {
				return fmt.Errorf("crypto: unwrap DEK version %d: %w", entry.Version, err)
			}

			rewrapped, err := wrapDEK(newKEK, entry.Version, mat.raw)
			if err != nil {
				return fmt.Errorf("crypto: rewrap DEK version %d: %w", entry.Version, err)
			}

			if err := tx.Model(&model.KeyringEntry{}).
				Where("version = ?", entry.Version).
				Update("wrapped_dek", rewrapped).Error; err != nil {
				return fmt.Errorf("crypto: update wrapped DEK version %d: %w", entry.Version, err)
			}

			reloaded[entry.Version] = mat
			if entry.Status == StatusActive {
				activeVersion = entry.Version
			}
		}
		return nil
	})
	if err != nil {
		return err
	}

	kr.provider = newProvider
	kr.deks = reloaded
	kr.activeVersion = activeVersion
	return nil
}

// Status returns all keyring entries ordered by version ascending.
func (kr *Keyring) Status(ctx context.Context) ([]model.KeyringEntry, error) {
	var entries []model.KeyringEntry
	if err := kr.db.WithContext(ctx).Order("version ASC").Find(&entries).Error; err != nil {
		return nil, fmt.Errorf("crypto: query keyring status: %w", err)
	}
	return entries, nil
}

// Summary returns the in-memory active DEK version and total loaded key count.
func (kr *Keyring) Summary() (activeVersion int, keyCount int) {
	kr.mu.RLock()
	defer kr.mu.RUnlock()
	return kr.activeVersion, len(kr.deks)
}

// Encrypt encrypts plaintext using the active DEK and binds table, column, rowID,
// and key version into AES-256-GCM AAD.
// Wire format: 4-byte big-endian key_version || 12-byte GCM nonce || GCM ciphertext+tag.
func (kr *Keyring) Encrypt(table, column, rowID string, plaintext []byte) ([]byte, error) {
	if table == "" || column == "" || rowID == "" {
		return nil, ErrInvalidAAD
	}

	kr.mu.RLock()
	version := kr.activeVersion
	mat, ok := kr.deks[version]
	kr.mu.RUnlock()

	if version == 0 || !ok {
		return nil, ErrNoActiveDEK
	}

	gcm, err := newGCM(mat.encKey)
	if err != nil {
		return nil, err
	}

	nonce, err := randomBytes(gcmNonceSize)
	if err != nil {
		return nil, err
	}

	aad := formatAAD(table, column, rowID, version)
	out := make([]byte, versionHeaderSize+gcmNonceSize, versionHeaderSize+gcmNonceSize+len(plaintext)+gcmTagSize)
	binary.BigEndian.PutUint32(out[:versionHeaderSize], uint32(version))
	copy(out[versionHeaderSize:], nonce)
	out = gcm.Seal(out, nonce, plaintext, aad)
	return out, nil
}

// Decrypt verifies the AAD and decrypts a ciphertext produced by Encrypt.
func (kr *Keyring) Decrypt(table, column, rowID string, ciphertext []byte) ([]byte, error) {
	if table == "" || column == "" || rowID == "" {
		return nil, ErrInvalidAAD
	}

	if len(ciphertext) < versionHeaderSize+gcmNonceSize+gcmTagSize {
		return nil, ErrInvalidCiphertext
	}

	version := int(binary.BigEndian.Uint32(ciphertext[:versionHeaderSize]))

	kr.mu.RLock()
	mat, ok := kr.deks[version]
	kr.mu.RUnlock()

	if !ok {
		return nil, fmt.Errorf("%w: %d", ErrUnknownKeyVersion, version)
	}

	gcm, err := newGCM(mat.encKey)
	if err != nil {
		return nil, err
	}

	nonce := ciphertext[versionHeaderSize : versionHeaderSize+gcmNonceSize]
	sealed := ciphertext[versionHeaderSize+gcmNonceSize:]
	aad := formatAAD(table, column, rowID, version)

	plaintext, err := gcm.Open(nil, nonce, sealed, aad)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrDecryptFailed, err)
	}
	return plaintext, nil
}

// BlindIndex computes a 16-byte keyed HMAC-SHA256 blind index for exact-match lookups
// on encrypted columns using the active DEK's blind-index subkey.
func (kr *Keyring) BlindIndex(domain, value string) ([]byte, error) {
	kr.mu.RLock()
	version := kr.activeVersion
	mat, ok := kr.deks[version]
	kr.mu.RUnlock()

	if version == 0 || !ok {
		return nil, ErrNoActiveDEK
	}

	normalized := strings.ToLower(strings.TrimSpace(value))
	mac := hmac.New(sha256.New, mat.bidxKey)
	mac.Write([]byte(domain))
	mac.Write([]byte{0})
	mac.Write([]byte(normalized))
	sum := mac.Sum(nil)

	out := make([]byte, blindIndexSize)
	copy(out, sum[:blindIndexSize])
	return out, nil
}

func loadKEK(ctx context.Context, provider KEKProvider) ([]byte, error) {
	kek, err := provider.Key(ctx)
	if err != nil {
		return nil, err
	}
	if len(kek) != keySize {
		return nil, fmt.Errorf("%w: got %d bytes, want %d", ErrInvalidKEK, len(kek), keySize)
	}
	return kek, nil
}

func wrapDEK(kek []byte, version int, dek []byte) ([]byte, error) {
	gcm, err := newGCM(kek)
	if err != nil {
		return nil, err
	}
	nonce, err := randomBytes(gcmNonceSize)
	if err != nil {
		return nil, err
	}
	aad := fmt.Appendf(nil, "keyring|wrapped_dek|%d", version)
	out := make([]byte, gcmNonceSize, gcmNonceSize+len(dek)+gcmTagSize)
	copy(out, nonce)
	return gcm.Seal(out, nonce, dek, aad), nil
}

func unwrapDEKMaterial(kek []byte, version int, wrapped []byte) (dekMaterial, error) {
	if len(wrapped) < gcmNonceSize+gcmTagSize {
		return dekMaterial{}, ErrInvalidCiphertext
	}
	gcm, err := newGCM(kek)
	if err != nil {
		return dekMaterial{}, err
	}
	nonce := wrapped[:gcmNonceSize]
	sealed := wrapped[gcmNonceSize:]
	aad := fmt.Appendf(nil, "keyring|wrapped_dek|%d", version)

	raw, err := gcm.Open(nil, nonce, sealed, aad)
	if err != nil {
		return dekMaterial{}, fmt.Errorf("%w: %w", ErrDecryptFailed, err)
	}
	if len(raw) != keySize {
		return dekMaterial{}, fmt.Errorf("crypto: unwrapped DEK has length %d, want %d", len(raw), keySize)
	}
	return deriveDEKMaterial(raw)
}

func deriveDEKMaterial(raw []byte) (dekMaterial, error) {
	encKey, err := hkdf.Key(sha256.New, raw, nil, hkdfInfoEnc, keySize)
	if err != nil {
		return dekMaterial{}, fmt.Errorf("crypto: derive encryption subkey: %w", err)
	}
	bidxKey, err := hkdf.Key(sha256.New, raw, nil, hkdfInfoBidx, keySize)
	if err != nil {
		return dekMaterial{}, fmt.Errorf("crypto: derive blind-index subkey: %w", err)
	}

	rawCopy := make([]byte, len(raw))
	copy(rawCopy, raw)
	return dekMaterial{
		raw:     rawCopy,
		encKey:  encKey,
		bidxKey: bidxKey,
	}, nil
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("crypto: init AES cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("crypto: init GCM: %w", err)
	}
	return gcm, nil
}

func formatAAD(table, column, rowID string, version int) []byte {
	return fmt.Appendf(nil, "%s|%s|%s|%d", table, column, rowID, version)
}

func randomBytes(n int) ([]byte, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return nil, fmt.Errorf("crypto: read random bytes: %w", err)
	}
	return b, nil
}
