package auth

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestCredentialCodecPersistsKeyAndProtectsPassword(t *testing.T) {
	t.Parallel()

	keyPath := filepath.Join(t.TempDir(), "auth.key")
	codec, err := NewCredentialCodec(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	hash, encrypted, err := codec.Encode("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(hash, []byte("correct horse")) || bytes.Contains(encrypted, []byte("correct horse")) {
		t.Fatal("stored credential contains plaintext password")
	}
	if err := codec.Verify(hash, "correct horse battery staple"); err != nil {
		t.Fatalf("Verify() error = %v", err)
	}
	if err := codec.Verify(hash, "wrong password"); err == nil {
		t.Fatal("Verify() accepted wrong password")
	}

	reopened, err := NewCredentialCodec(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	plaintext, err := reopened.DecryptToken(encrypted)
	if err != nil || string(plaintext) != "correct horse battery staple" {
		t.Fatalf("DecryptToken() = %q, %v", plaintext, err)
	}
	info, err := os.Stat(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("credential key mode = %o, want 600", info.Mode().Perm())
	}
}

func TestAPIKeysAreBoundToConnectionAndEndpoint(t *testing.T) {
	path := filepath.Join(t.TempDir(), "auth.key")
	codec, err := NewCredentialCodec(path)
	if err != nil {
		t.Fatal(err)
	}
	key := string(bytes.Repeat([]byte("secret"), 20))
	const endpoint = "https://example.test/torznab"
	sealed, err := codec.SealAPIKey("first", endpoint, key)
	if err != nil || bytes.Contains(sealed, []byte(key)) {
		t.Fatalf("seal API key: %v", err)
	}
	reopened, err := NewCredentialCodec(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := reopened.OpenAPIKey("first", endpoint, sealed); err != nil || got != key {
		t.Fatalf("restore API key: %v", err)
	}
	if _, err := reopened.OpenAPIKey("second", endpoint, sealed); err == nil {
		t.Fatal("accepted a different connection")
	}
	if _, err := reopened.OpenAPIKey("first", endpoint+"/other", sealed); err == nil {
		t.Fatal("accepted a different endpoint")
	}
	if _, err := reopened.DecryptToken(sealed); err == nil {
		t.Fatal("accepted an API key as a password token")
	}
}
