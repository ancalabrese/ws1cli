package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// Store abstracts persistent config storage so callers and tests can inject it.
type Store interface {
	// Load reads and returns the stored configuration.
	Load() (Config, error)
	// Save persists cfg atomically to storage.
	Save(cfg Config) error
	// Delete removes the stored configuration if it exists.
	Delete() error
}

// FileStore persists Config as JSON at a filesystem path.
type FileStore struct {
	path string
}

// NewFileStore returns a FileStore targeting path.
func NewFileStore(path string) *FileStore {
	return &FileStore{path: path}
}

// DefaultFileStore returns a FileStore at the standard user config directory.
func DefaultFileStore() (*FileStore, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	return NewFileStore(filepath.Join(dir, "ws1", "config.json")), nil
}

// Load reads and decodes the JSON config file.
func (s *FileStore) Load() (Config, error) {
	f, err := os.Open(s.path)
	if err != nil {
		return Config{}, err
	}
	defer f.Close()
	var cfg Config
	if err := json.NewDecoder(f).Decode(&cfg); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Save writes cfg atomically via a temporary file with 0600 permissions.
func (s *FileStore) Save(cfg Config) error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	enc := json.NewEncoder(tmp)
	enc.SetIndent("", "  ")
	if err := enc.Encode(cfg); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, s.path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// Delete removes the config file if present.
func (s *FileStore) Delete() error {
	err := os.Remove(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
