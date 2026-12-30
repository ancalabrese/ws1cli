package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFileStore_SaveAndLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "config.json")
	store := NewFileStore(path)

	// Pre-create with overly permissive mode to verify atomic Save tightens permissions.
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll error: %v", err)
	}
	if err := os.WriteFile(path, []byte(`{}`), 0o644); err != nil {
		t.Fatalf("WriteFile error: %v", err)
	}

	want := Config{
		Server:        "as1831.awmdm.com",
		Version:       V2607,
		Token:         "tok-123",
		Tenant:        "tenant-abc",
		ClientID:      "cid",
		ClientSecret:  "csec",
		TokenEndpoint: "https://na.uemauth.vmwservices.com/connect/token",
		ExpiresAt:     1700000000,
	}

	if err := store.Save(want); err != nil {
		t.Fatalf("Save() unexpected error: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat() unexpected error: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("config file perm = %o, want 600", perm)
	}

	got, err := store.Load()
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}
	if got != want {
		t.Fatalf("Load() = %+v, want %+v", got, want)
	}
}

func TestFileStore_Delete(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	store := NewFileStore(path)

	if err := store.Delete(); err != nil {
		t.Fatalf("Delete() on missing file unexpected error: %v", err)
	}

	if err := store.Save(Config{Server: "example.awmdm.com"}); err != nil {
		t.Fatalf("Save() unexpected error: %v", err)
	}
	if err := store.Delete(); err != nil {
		t.Fatalf("Delete() unexpected error: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected config file to be deleted, stat err = %v", err)
	}
}
