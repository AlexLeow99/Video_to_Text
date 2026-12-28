package config

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadOrCreateSessionSecretPersists(t *testing.T) {
	dir := t.TempDir()
	key, path, created, err := loadOrCreateSessionSecret(dir)
	if err != nil {
		t.Fatalf("first load failed: %v", err)
	}
	if !created {
		t.Fatal("first load should create a new session secret")
	}
	if path != filepath.Join(dir, ".session-secret") {
		t.Fatalf("unexpected key path: %s", path)
	}
	raw, err := base64.RawURLEncoding.DecodeString(key)
	if err != nil || len(raw) != 32 {
		t.Fatalf("expected a 32-byte random key, got %q (%v)", key, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("session secret file was not created: %v", err)
	}
	if info.IsDir() || info.Size() == 0 {
		t.Fatalf("unexpected session secret file: %+v", info)
	}

	again, againPath, againCreated, err := loadOrCreateSessionSecret(dir)
	if err != nil {
		t.Fatalf("second load failed: %v", err)
	}
	if againCreated {
		t.Fatal("second load should reuse the existing session secret")
	}
	if again != key || againPath != path {
		t.Fatalf("session secret changed between loads: %q != %q", again, key)
	}

	other, _, otherCreated, err := loadOrCreateSessionSecret(t.TempDir())
	if err != nil {
		t.Fatalf("independent directory load failed: %v", err)
	}
	if !otherCreated || other == key {
		t.Fatal("independent directories should receive independent random keys")
	}
}

func TestLoadOrCreateSessionSecretReplacesLegacyFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".session-secret")
	if err := os.WriteFile(path, []byte(legacyDevelopmentSecret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	key, _, created, err := loadOrCreateSessionSecret(dir)
	if err != nil {
		t.Fatalf("load failed: %v", err)
	}
	if !created || key == legacyDevelopmentSecret {
		t.Fatal("legacy public key must be replaced with a private random key")
	}
}
