package config

import (
	"fmt"
	"slices"
	"strings"
)

// Config holds persistent CLI configuration and OAuth2 credentials.
type Config struct {
	// Server is the Workspace ONE UEM API hostname (e.g. "as1831.awmdm.com").
	Server string `json:"server"`
	// Version is the configured Workspace ONE UEM release version.
	Version Version `json:"version"`
	// Token is the active OAuth2 bearer access token.
	Token string `json:"token"`
	// Tenant is the optional aw-tenant-code header value.
	Tenant string `json:"tenant,omitempty"`
	// ClientID is the OAuth2 client ID used for automatic token refresh.
	ClientID string `json:"client_id,omitempty"`
	// ClientSecret is the OAuth2 client secret used for automatic token refresh.
	ClientSecret string `json:"client_secret,omitempty"`
	// TokenEndpoint is the OAuth2 token URL used for automatic refresh.
	TokenEndpoint string `json:"token_endpoint,omitempty"`
	// ExpiresAt is the Unix timestamp when Token expires.
	ExpiresAt int64 `json:"expires_at,omitempty"`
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
	// V2410 represents Workspace ONE UEM release 2410.
	V2410 Version = iota + 1
	// V2506 represents Workspace ONE UEM release 2506.
	V2506
	// V2509 represents Workspace ONE UEM release 2509.
	V2509
	// V2602 represents Workspace ONE UEM release 2602.
	V2602
	// V2604 represents Workspace ONE UEM release 2604.
	V2604
	// V2607 represents Workspace ONE UEM release 2607.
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
	// Value holds the parsed UEM release version.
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
