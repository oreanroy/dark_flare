package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const prefix = "enc:v1:"

var ErrNotConfigured = errors.New("token encryption is not configured")

// Box encrypts secrets with AES-256-GCM. Ciphertext is enc:v1: plus base64(nonce|ciphertext).
type Box struct {
	gcm cipher.AEAD
}

func New(key []byte) (*Box, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("encryption key must be 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Box{gcm: gcm}, nil
}

// Load uses TOKEN_ENCRYPTION_KEY when set. Otherwise it reads or creates a key file
// next to the sqlite database so the API and the pipeline worker share one key.
func Load(envKey, databasePath string) (*Box, error) {
	envKey = strings.TrimSpace(envKey)
	var key []byte
	var err error
	if envKey != "" {
		key, err = parseKey(envKey)
	} else {
		key, err = readOrCreateKey(keyPath(databasePath))
	}
	if err != nil {
		return nil, err
	}
	return New(key)
}

// Sealed reports whether value was produced by Encrypt.
func (b *Box) Sealed(value string) bool {
	return strings.HasPrefix(value, prefix)
}

func (b *Box) Encrypt(plain string) (string, error) {
	if b == nil || b.gcm == nil {
		return "", ErrNotConfigured
	}
	nonce := make([]byte, b.gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := b.gcm.Seal(nonce, nonce, []byte(plain), nil)
	return prefix + base64.StdEncoding.EncodeToString(sealed), nil
}

func (b *Box) Decrypt(enc string) (string, error) {
	if b == nil || b.gcm == nil {
		return "", ErrNotConfigured
	}
	if !strings.HasPrefix(enc, prefix) {
		return "", fmt.Errorf("token is not encrypted")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(enc, prefix))
	if err != nil {
		return "", fmt.Errorf("decode token: %w", err)
	}
	ns := b.gcm.NonceSize()
	if len(raw) < ns {
		return "", fmt.Errorf("token ciphertext is truncated")
	}
	plain, err := b.gcm.Open(nil, raw[:ns], raw[ns:], nil)
	if err != nil {
		return "", fmt.Errorf("decrypt token: %w", err)
	}
	return string(plain), nil
}

func parseKey(s string) ([]byte, error) {
	if b, err := base64.StdEncoding.DecodeString(s); err == nil && len(b) == 32 {
		return b, nil
	}
	if b, err := base64.RawStdEncoding.DecodeString(s); err == nil && len(b) == 32 {
		return b, nil
	}
	sum := sha256.Sum256([]byte(s))
	return sum[:], nil
}

func keyPath(databasePath string) string {
	dir := filepath.Dir(databasePath)
	if dir == "" || dir == "." {
		dir = "."
	}
	return filepath.Join(dir, ".token_key")
}

func readOrCreateKey(path string) ([]byte, error) {
	if b, err := os.ReadFile(path); err == nil {
		return decodeKeyFile(b)
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	key := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, err
	}
	encoded := base64.StdEncoding.EncodeToString(key) + "\n"
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			b, rerr := os.ReadFile(path)
			if rerr != nil {
				return nil, rerr
			}
			return decodeKeyFile(b)
		}
		return nil, err
	}
	defer f.Close()
	if _, err := f.WriteString(encoded); err != nil {
		return nil, err
	}
	return key, nil
}

func decodeKeyFile(b []byte) ([]byte, error) {
	s := strings.TrimSpace(string(b))
	key, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("token key file: %w", err)
	}
	if len(key) != 32 {
		return nil, fmt.Errorf("token key file must decode to 32 bytes")
	}
	return key, nil
}
