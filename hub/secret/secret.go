package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	keyFile = "master.key"
	keySize = 32
)

// Box seals and unseals small secrets with AES-256-GCM.
type Box struct{ aead cipher.AEAD }

// Open returns a Box keyed by envKey (the value of OVP_MASTER_KEY) or, when
// envKey is empty, by <dataDir>/master.key, which is generated on first use.
func Open(dataDir string, envKey string) (*Box, error) {
	var key []byte
	if envKey != "" {
		k, err := decodeKey(envKey)
		if err != nil {
			return nil, fmt.Errorf("secret: OVP_MASTER_KEY: %w", err)
		}
		key = k
	} else {
		k, err := loadOrCreate(filepath.Join(dataDir, keyFile))
		if err != nil {
			return nil, err
		}
		key = k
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

// decodeKey errors never include the key text.
func decodeKey(s string) ([]byte, error) {
	k, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil {
		return nil, errors.New("not valid base64")
	}
	if len(k) != keySize {
		return nil, fmt.Errorf("key must be %d bytes, got %d", keySize, len(k))
	}
	return k, nil
}

func readKeyFile(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	k, err := decodeKey(string(data))
	if err != nil {
		return nil, fmt.Errorf("secret: %s: %w", path, err)
	}
	return k, nil
}

func loadOrCreate(path string) ([]byte, error) {
	k, err := readKeyFile(path)
	if err == nil {
		return k, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, wrap(err)
	}
	key := make([]byte, keySize)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("secret: %w", err)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("secret: %w", err)
	}
	// Write a private temp file, then hard-link it into place: the key file
	// appears complete or not at all, and an existing one is never replaced.
	tmp, err := os.CreateTemp(dir, keyFile+".tmp-*") // created 0600
	if err != nil {
		return nil, fmt.Errorf("secret: %w", err)
	}
	defer os.Remove(tmp.Name())
	_, werr := tmp.WriteString(base64.StdEncoding.EncodeToString(key) + "\n")
	serr := tmp.Sync()
	cerr := tmp.Close()
	if err := errors.Join(werr, serr, cerr); err != nil {
		return nil, fmt.Errorf("secret: %w", err)
	}
	if err := os.Link(tmp.Name(), path); err != nil {
		if errors.Is(err, fs.ErrExist) {
			// Another process created it first; use that key.
			k, rerr := readKeyFile(path)
			return k, wrap(rerr)
		}
		return nil, fmt.Errorf("secret: %w", err)
	}
	return key, nil
}

func wrap(err error) error {
	if err == nil || strings.HasPrefix(err.Error(), "secret:") {
		return err
	}
	return fmt.Errorf("secret: %w", err)
}

// Seal returns nonce||ciphertext.
func (b *Box) Seal(plaintext []byte) ([]byte, error) {
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("secret: %w", err)
	}
	return b.aead.Seal(nonce, nonce, plaintext, nil), nil
}

// Unseal reverses Seal.
func (b *Box) Unseal(sealed []byte) ([]byte, error) {
	n := b.aead.NonceSize()
	if len(sealed) < n+b.aead.Overhead() {
		return nil, errors.New("secret: sealed value too short")
	}
	out, err := b.aead.Open(nil, sealed[:n], sealed[n:], nil)
	if err != nil {
		return nil, errors.New("secret: cannot decrypt (wrong master key or corrupted data)")
	}
	return out, nil
}
