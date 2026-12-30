package auth

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/crypto/bcrypt"
)

const (
	credentialKeySize = 32
	credentialVersion = byte(1)
)

type CredentialCodec struct {
	aead cipher.AEAD
}

func NewCredentialCodec(keyPath string) (*CredentialCodec, error) {
	key, err := loadOrCreateKey(keyPath)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create credential cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create credential encryption: %w", err)
	}
	return &CredentialCodec{aead: aead}, nil
}

func (c *CredentialCodec) Encode(password string) ([]byte, []byte, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, nil, fmt.Errorf("hash password: %w", err)
	}
	sealed, err := c.seal(password, nil)
	if err != nil {
		return nil, nil, err
	}
	return hash, sealed, nil
}

// SealAPIKey binds an API key to the connection that may use it. Password
// tokens keep their original format and have no associated data.
func (c *CredentialCodec) SealAPIKey(connectionID, endpoint, key string) ([]byte, error) {
	return c.seal(key, apiKeyContext(connectionID, endpoint))
}

func (c *CredentialCodec) OpenAPIKey(connectionID, endpoint string, encrypted []byte) (string, error) {
	plaintext, err := c.open(encrypted, apiKeyContext(connectionID, endpoint))
	return string(plaintext), err
}

func apiKeyContext(connectionID, endpoint string) []byte {
	return []byte("discovery-api-key\x00" + connectionID + "\x00" + endpoint)
}

// Import locators are scoped to one job and cannot be used as credentials.
func (c *CredentialCodec) SealImportURI(id, uri string) ([]byte, error) {
	return c.seal(uri, []byte("import-uri\x00"+id))
}

func (c *CredentialCodec) OpenImportURI(id string, encrypted []byte) (string, error) {
	plaintext, err := c.open(encrypted, []byte("import-uri\x00"+id))
	return string(plaintext), err
}

func (c *CredentialCodec) seal(secret string, context []byte) ([]byte, error) {
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("create credential nonce: %w", err)
	}
	sealed := make([]byte, 1, 1+len(nonce)+len(secret)+c.aead.Overhead())
	sealed[0] = credentialVersion
	sealed = append(sealed, nonce...)
	return c.aead.Seal(sealed, nonce, []byte(secret), context), nil
}

func (c *CredentialCodec) Verify(passwordHash []byte, password string) error {
	if err := bcrypt.CompareHashAndPassword(passwordHash, []byte(password)); err != nil {
		return fmt.Errorf("verify password: %w", err)
	}
	return nil
}

func (c *CredentialCodec) DecryptToken(encrypted []byte) ([]byte, error) {
	return c.open(encrypted, nil)
}

func (c *CredentialCodec) open(encrypted, context []byte) ([]byte, error) {
	nonceSize := c.aead.NonceSize()
	if len(encrypted) < 1+nonceSize+c.aead.Overhead() || encrypted[0] != credentialVersion {
		return nil, errors.New("invalid encrypted credential")
	}
	plaintext, err := c.aead.Open(nil, encrypted[1:1+nonceSize], encrypted[1+nonceSize:], context)
	if err != nil {
		return nil, fmt.Errorf("decrypt credential: %w", err)
	}
	return plaintext, nil
}

func loadOrCreateKey(path string) ([]byte, error) {
	key, err := os.ReadFile(path)
	if err == nil {
		if len(key) != credentialKeySize {
			return nil, fmt.Errorf("credential key %q must contain %d bytes", path, credentialKeySize)
		}
		return key, nil
	}
	if !os.IsNotExist(err) {
		return nil, fmt.Errorf("read credential key: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create credential key directory: %w", err)
	}
	key = make([]byte, credentialKeySize)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("generate credential key: %w", err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if os.IsExist(err) {
		return loadOrCreateKey(path)
	}
	if err != nil {
		return nil, fmt.Errorf("create credential key: %w", err)
	}
	if _, err := file.Write(key); err != nil {
		file.Close()
		return nil, fmt.Errorf("write credential key: %w", err)
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return nil, fmt.Errorf("sync credential key: %w", err)
	}
	if err := file.Close(); err != nil {
		return nil, fmt.Errorf("close credential key: %w", err)
	}
	return key, nil
}
