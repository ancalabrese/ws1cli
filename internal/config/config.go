package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Config holds persistent CLI configuration and OAuth2 credentials.
type Config struct {
	Server        string  `json:"server"`
	Version       Version `json:"version"`
	Token         string  `json:"token"`
	Tenant        string  `json:"tenant,omitempty"`
	ClientID      string  `json:"client_id,omitempty"`
	ClientSecret  string  `json:"client_secret,omitempty"`
	TokenEndpoint string  `json:"token_endpoint,omitempty"`
	ExpiresAt     int64   `json:"expires_at,omitempty"`
}

// ClearAuth removes authentication fields while keeping server, version, and tenant.
func (c *Config) ClearAuth() {
	c.Token = ""
	c.ClientID = ""
	c.ClientSecret = ""
	c.TokenEndpoint = ""
	c.ExpiresAt = 0
}

// Version identifies a Workspace ONE UEM server release.
type Version int

const (
	V2410 Version = iota + 1
	V2506
	V2509
	V2602
	V2604
	V2607
)

var supportedVersions = []Version{V2410, V2506, V2509, V2602, V2604, V2607}

var versionNames = map[Version]string{
	V2410: "2410",
	V2506: "2506",
	V2509: "2509",
	V2602: "2602",
	V2604: "2604",
	V2607: "2607",
}

// String returns the canonical release string (e.g. "2607") or "unknown".
func (v Version) String() string {
	if s, ok := versionNames[v]; ok {
		return s
	}
	return "unknown"
}

// IsSupported reports whether v is a supported UEM release.
func (v Version) IsSupported() bool {
	return slices.Contains(supportedVersions, v)
}

// ParseVersion converts a release string into a supported Version.
func ParseVersion(s string) (Version, error) {
	for _, v := range supportedVersions {
		if versionNames[v] == s {
			return v, nil
		}
	}
	names := make([]string, len(supportedVersions))
	for i, v := range supportedVersions {
		names[i] = versionNames[v]
	}
	return 0, fmt.Errorf("must be one of: %s", strings.Join(names, ", "))
}

// VersionFlag implements pflag.Value for UEM release versions.
type VersionFlag struct {
	Value Version
}

// String returns the string form of the version flag.
func (f *VersionFlag) String() string {
	if f.Value == 0 {
		return ""
	}
	return versionNames[f.Value]
}

// Type returns the pipe-delimited list of supported versions for flag help output.
func (f *VersionFlag) Type() string {
	names := make([]string, len(supportedVersions))
	for i, v := range supportedVersions {
		names[i] = versionNames[v]
	}
	return strings.Join(names, "|")
}

// Set parses and validates a version string.
func (f *VersionFlag) Set(s string) error {
	v, err := ParseVersion(s)
	if err != nil {
		return err
	}
	f.Value = v
	return nil
}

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
