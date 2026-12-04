// Package secret encrypts provider credentials at rest with AES-256-GCM using
// CENTRUM_SECRET_KEY. Ciphertexts are versioned: 0x01 || nonce(12) || sealed.
//
// Always pass associated data that binds the ciphertext to its row, e.g. the
// competition ID bytes (competitionID[:]) for competition_integrations, so a
// ciphertext copied to another row fails to decrypt.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
)

const version1 byte = 0x01

// ErrDecrypt is returned when a ciphertext is malformed, was produced with a
// different key, or the associated data does not match.
var ErrDecrypt = errors.New("secret: cannot decrypt")

// Box encrypts and decrypts small secrets. It is safe for concurrent use.
type Box struct {
	aead cipher.AEAD
}

// New returns a Box for a 32-byte key.
func New(key []byte) (*Box, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("secret: key must be 32 bytes, got %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("secret: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("secret: %w", err)
	}
	return &Box{aead: aead}, nil
}

// Seal encrypts plaintext bound to associatedData.
func (b *Box) Seal(plaintext, associatedData []byte) ([]byte, error) {
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("secret: nonce: %w", err)
	}
	out := make([]byte, 0, 1+len(nonce)+len(plaintext)+b.aead.Overhead())
	out = append(out, version1)
	out = append(out, nonce...)
	return b.aead.Seal(out, nonce, plaintext, associatedData), nil
}

// Open decrypts a value produced by Seal with the same associatedData.
func (b *Box) Open(ciphertext, associatedData []byte) ([]byte, error) {
	ns := b.aead.NonceSize()
	if len(ciphertext) < 1+ns+b.aead.Overhead() || ciphertext[0] != version1 {
		return nil, ErrDecrypt
	}
	nonce := ciphertext[1 : 1+ns]
	plain, err := b.aead.Open(nil, nonce, ciphertext[1+ns:], associatedData)
	if err != nil {
		return nil, ErrDecrypt
	}
	return plain, nil
}

// SealJSON marshals v to JSON and seals it.
func (b *Box) SealJSON(v any, associatedData []byte) ([]byte, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("secret: marshal: %w", err)
	}
	return b.Seal(data, associatedData)
}

// OpenJSON opens ciphertext and unmarshals the JSON into v.
func (b *Box) OpenJSON(ciphertext, associatedData []byte, v any) error {
	plain, err := b.Open(ciphertext, associatedData)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(plain, v); err != nil {
		return fmt.Errorf("secret: unmarshal: %w", err)
	}
	return nil
}
