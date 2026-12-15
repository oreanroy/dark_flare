package secret

import (
	"path/filepath"
	"testing"
)

func TestEncryptRoundTrip(t *testing.T) {
	box, err := New([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	enc, err := box.Encrypt("glsa_secret")
	if err != nil {
		t.Fatal(err)
	}
	if enc == "glsa_secret" || len(enc) < len(prefix) {
		t.Fatalf("ciphertext=%q", enc)
	}
	got, err := box.Decrypt(enc)
	if err != nil {
		t.Fatal(err)
	}
	if got != "glsa_secret" {
		t.Fatalf("got %q", got)
	}
	other, err := New([]byte("abcdef0123456789abcdef0123456789"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Decrypt(enc); err == nil {
		t.Fatal("expected decrypt failure with a different key")
	}
}

func TestLoadCreatesSharedKeyFile(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "darkflare.db")
	a, err := Load("", db)
	if err != nil {
		t.Fatal(err)
	}
	enc, err := a.Encrypt("tok")
	if err != nil {
		t.Fatal(err)
	}
	b, err := Load("", db)
	if err != nil {
		t.Fatal(err)
	}
	got, err := b.Decrypt(enc)
	if err != nil {
		t.Fatal(err)
	}
	if got != "tok" {
		t.Fatalf("got %q", got)
	}
}

func TestParseKeyPassphrase(t *testing.T) {
	box, err := Load("test-passphrase", "")
	if err != nil {
		t.Fatal(err)
	}
	enc, err := box.Encrypt("abc")
	if err != nil {
		t.Fatal(err)
	}
	again, err := Load("test-passphrase", "")
	if err != nil {
		t.Fatal(err)
	}
	got, err := again.Decrypt(enc)
	if err != nil || got != "abc" {
		t.Fatalf("got %q err %v", got, err)
	}
}
