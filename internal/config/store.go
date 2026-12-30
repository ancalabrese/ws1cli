package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// Store abstracts persistent config storage so callers and tests can inject it.
type Store interface {
	Load() (Config, error)
	Save(cfg Config) error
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

// Save writes cfg as indented JSON with 0600 permissions.
func (s *FileStore) Save(cfg Config) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(s.path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	if err := enc.Encode(cfg); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// Delete removes the config file if present.
func (s *FileStore) Delete() error {
	err := os.Remove(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
