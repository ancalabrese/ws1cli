package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseVersion(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    Version
		wantErr bool
	}{
		{name: "success_2410", input: "2410", want: V2410},
		{name: "success_2506", input: "2506", want: V2506},
		{name: "success_2607", input: "2607", want: V2607},
		{name: "unsupported_version", input: "2201", wantErr: true},
		{name: "empty_version", input: "", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseVersion(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ParseVersion(%q) expected error, got %v", tc.input, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseVersion(%q) unexpected error: %v", tc.input, err)
			}
			if got != tc.want {
				t.Fatalf("ParseVersion(%q) = %v, want %v", tc.input, got, tc.want)
			}
		})
	}
}

func TestFileStore_SaveAndLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "config.json")
	store := NewFileStore(path)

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

	// Deleting a non-existent file should succeed cleanly.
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

func TestConfig_ClearAuth(t *testing.T) {
	cfg := Config{
		Server:        "as1831.awmdm.com",
		Version:       V2607,
		Tenant:        "tenant-1",
		Token:         "secret-tok",
		ClientID:      "cid",
		ClientSecret:  "csec",
		TokenEndpoint: "https://auth.example/token",
		ExpiresAt:     123456,
	}

	cfg.ClearAuth()

	if cfg.Server != "as1831.awmdm.com" || cfg.Version != V2607 || cfg.Tenant != "tenant-1" {
		t.Fatalf("ClearAuth() modified non-auth fields: %+v", cfg)
	}
	if cfg.Token != "" || cfg.ClientID != "" || cfg.ClientSecret != "" || cfg.TokenEndpoint != "" || cfg.ExpiresAt != 0 {
		t.Fatalf("ClearAuth() left auth fields populated: %+v", cfg)
	}
}
