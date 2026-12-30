package config

import "testing"

func TestParseVersion(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    Version
		wantErr bool
	}{
		{name: "version_2410_parsed", input: "2410", want: V2410},
		{name: "version_2506_parsed", input: "2506", want: V2506},
		{name: "success", input: "2607", want: V2607},
		{name: "unsupported_version_error", input: "2201", wantErr: true},
		{name: "empty_version_error", input: "", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseVersion(tc.input)
			if (err != nil) != tc.wantErr {
				t.Fatalf("ParseVersion(%q) error = %v, wantErr %v", tc.input, err, tc.wantErr)
			}
			if tc.wantErr {
				return
			}
			if got != tc.want {
				t.Fatalf("ParseVersion(%q) = %v, want %v", tc.input, got, tc.want)
			}
		})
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
