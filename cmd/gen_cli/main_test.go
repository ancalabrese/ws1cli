package main

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTagToSubgroup(t *testing.T) {
	tests := []struct {
		name string
		tag  string
		want string
	}{
		{name: "simple_with_version", tag: "DevicesV2", want: "devices"},
		{name: "camel_case_with_version", tag: "SmartGroupsV2", want: "smart-groups"},
		{name: "acronym_prefix", tag: "MEMDevices", want: "mem-devices"},
		{name: "acronym_with_version", tag: "ADDiscoveredDevicesV1", want: "ad-discovered-devices"},
		{name: "empty_tag", tag: "", want: "general"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tagToSubgroup(tc.tag); got != tc.want {
				t.Fatalf("tagToSubgroup(%q) = %q, want %q", tc.tag, got, tc.want)
			}
		})
	}
}

func TestOpUse(t *testing.T) {
	tests := []struct {
		name     string
		method   string
		fullPath string
		group    string
		subgroup string
		want     string
	}{
		{
			name:     "strips_group_and_subgroup",
			method:   "get",
			fullPath: "/mdm/devices/search",
			group:    "mdm",
			subgroup: "devices",
			want:     "get-search",
		},
		{
			name:     "root_subgroup_path",
			method:   "post",
			fullPath: "/mdm/devices",
			group:    "mdm",
			subgroup: "devices",
			want:     "post",
		},
		{
			name:     "strips_path_params",
			method:   "delete",
			fullPath: "/mdm/devices/{id}",
			group:    "mdm",
			subgroup: "devices",
			want:     "delete",
		},
		{
			name:     "strips_interior_path_param",
			method:   "get",
			fullPath: "/mdm/devices/manufacturers/{manufacturerId}/models",
			group:    "mdm",
			subgroup: "devices",
			want:     "get-manufacturers-models",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := opUse(tc.method, tc.fullPath, tc.group, tc.subgroup); got != tc.want {
				t.Fatalf("opUse() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestPickAccept(t *testing.T) {
	tests := []struct {
		name        string
		opMap       map[string]any
		specVersion string
		want        string
	}{
		{
			name:        "normalizes_whitespace_typo",
			opMap:       map[string]any{"produces": []any{"application /json;version=1"}},
			specVersion: "1",
			want:        "application/json;version=1",
		},
		{
			name:        "prefers_json_over_xml",
			opMap:       map[string]any{"produces": []any{"application/xml;version=2", "application/json;version=2"}},
			specVersion: "2",
			want:        "application/json;version=2",
		},
		{
			name:        "prefers_scim_json",
			opMap:       map[string]any{"produces": []any{"application/scim+json;version=2"}},
			specVersion: "2",
			want:        "application/scim+json;version=2",
		},
		{
			name:        "fallback_to_spec_version",
			opMap:       map[string]any{},
			specVersion: "3",
			want:        "application/json;version=3",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := pickAccept(tc.opMap, tc.specVersion); got != tc.want {
				t.Fatalf("pickAccept() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestResolveCommandNames(t *testing.T) {
	tests := []struct {
		name         string
		ops          []opSpec
		reservations map[string]string
		want         map[string]string
		wantErr      bool
	}{
		{
			name: "param_collision_uses_by_suffix",
			ops: []opSpec{
				{
					group: "mdm", subgroup: "devices", use: "get", method: "GET",
					pathTemplate: "/mdm/devices/{id}", apiVersion: "1",
					params: []paramSpec{{name: "id", location: "InPath"}},
				},
				{
					group: "mdm", subgroup: "devices", use: "get", method: "GET",
					pathTemplate: "/mdm/devices/{uuid}", apiVersion: "1",
					params: []paramSpec{{name: "uuid", location: "InPath"}},
				},
			},
			want: map[string]string{
				"GET /mdm/devices/{id}@v1":   "mdm devices get-by-id",
				"GET /mdm/devices/{uuid}@v1": "mdm devices get-by-uuid",
			},
		},
		{
			name: "version_collision_uses_v_suffix",
			ops: []opSpec{
				{group: "mdm", subgroup: "devices", use: "get-search", method: "GET", pathTemplate: "/mdm/devices/search", apiVersion: "1"},
				{group: "mdm", subgroup: "devices", use: "get-search", method: "GET", pathTemplate: "/mdm/devices/search", apiVersion: "2"},
			},
			want: map[string]string{
				"GET /mdm/devices/search@v1": "mdm devices get-search",
				"GET /mdm/devices/search@v2": "mdm devices get-search-v2",
			},
		},
		{
			name: "reserved_name_preserved_when_new_collider_added",
			ops: []opSpec{
				{
					group: "mdm", subgroup: "widgets", use: "get", method: "GET",
					pathTemplate: "/mdm/widgets/{id}", apiVersion: "1",
					params: []paramSpec{{name: "id", location: "InPath"}},
				},
				{
					group: "mdm", subgroup: "widgets", use: "get", method: "GET",
					pathTemplate: "/mdm/widgets/{uuid}", apiVersion: "1",
					params: []paramSpec{{name: "uuid", location: "InPath"}},
				},
			},
			reservations: map[string]string{
				"GET /mdm/widgets/{id}@v1": "mdm widgets get",
			},
			want: map[string]string{
				"GET /mdm/widgets/{id}@v1":   "mdm widgets get",
				"GET /mdm/widgets/{uuid}@v1": "mdm widgets get-by-uuid",
			},
		},
		{
			name: "multi_version_and_multi_param",
			ops: []opSpec{
				{
					group: "mdm", subgroup: "profiles", use: "get", method: "GET",
					pathTemplate: "/mdm/profiles/{id}", apiVersion: "1",
					params: []paramSpec{{name: "id", location: "InPath"}},
				},
				{
					group: "mdm", subgroup: "profiles", use: "get", method: "GET",
					pathTemplate: "/mdm/profiles/{id}", apiVersion: "2",
					params: []paramSpec{{name: "id", location: "InPath"}},
				},
				{
					group: "mdm", subgroup: "profiles", use: "get", method: "GET",
					pathTemplate: "/mdm/profiles/{uuid}", apiVersion: "1",
					params: []paramSpec{{name: "uuid", location: "InPath"}},
				},
			},
			want: map[string]string{
				"GET /mdm/profiles/{id}@v1":   "mdm profiles get-by-id",
				"GET /mdm/profiles/{id}@v2":   "mdm profiles get-by-id-v2",
				"GET /mdm/profiles/{uuid}@v1": "mdm profiles get-by-uuid",
			},
		},
		{
			name: "reserved_collides_with_higher_version_unreserved",
			ops: []opSpec{
				{group: "mdm", subgroup: "devices", use: "get-search", method: "GET", pathTemplate: "/mdm/devices/search", apiVersion: "1"},
				{group: "mdm", subgroup: "devices", use: "get-search", method: "GET", pathTemplate: "/mdm/devices/search", apiVersion: "2"},
			},
			reservations: map[string]string{
				"GET /mdm/devices/search@v1": "mdm devices get-search",
			},
			want: map[string]string{
				"GET /mdm/devices/search@v1": "mdm devices get-search",
				"GET /mdm/devices/search@v2": "mdm devices get-search-v2",
			},
		},
		{
			name: "numeric_fallback_when_params_and_version_match",
			ops: []opSpec{
				{group: "mdm", subgroup: "devices", use: "get", method: "GET", pathTemplate: "/mdm/devices/a", apiVersion: "1"},
				{group: "mdm", subgroup: "devices", use: "get", method: "GET", pathTemplate: "/mdm/devices/b", apiVersion: "1"},
			},
			want: map[string]string{
				"GET /mdm/devices/a@v1": "mdm devices get",
				"GET /mdm/devices/b@v1": "mdm devices get-2",
			},
		},
		{
			name: "duplicate_op_key_error",
			ops: []opSpec{
				{group: "mdm", subgroup: "devices", use: "get", method: "GET", pathTemplate: "/mdm/devices", apiVersion: "1"},
				{group: "mdm", subgroup: "devices", use: "get", method: "GET", pathTemplate: "/mdm/devices", apiVersion: "1"},
			},
			wantErr: true,
		},
		{
			name: "duplicate_reserved_command_error",
			ops: []opSpec{
				{group: "mdm", subgroup: "devices", use: "get", method: "GET", pathTemplate: "/mdm/devices/{id}", apiVersion: "1"},
				{group: "mdm", subgroup: "devices", use: "get", method: "GET", pathTemplate: "/mdm/devices/{uuid}", apiVersion: "1"},
			},
			reservations: map[string]string{
				"GET /mdm/devices/{id}@v1":   "mdm devices get",
				"GET /mdm/devices/{uuid}@v1": "mdm devices get",
			},
			wantErr: true,
		},
		{
			name: "invalid_reserved_command_format_error",
			ops: []opSpec{
				{group: "mdm", subgroup: "devices", use: "get", method: "GET", pathTemplate: "/mdm/devices/{id}", apiVersion: "1"},
			},
			reservations: map[string]string{
				"GET /mdm/devices/{id}@v1": "only-two-parts here",
			},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			opsCopy := append([]opSpec(nil), tc.ops...)
			_, got, err := resolveCommandNames(opsCopy, tc.reservations)
			if (err != nil) != tc.wantErr {
				t.Fatalf("resolveCommandNames() error = %v, wantErr %v", err, tc.wantErr)
			}
			if tc.wantErr {
				return
			}
			if !maps.Equal(got, tc.want) {
				t.Fatalf("got reservations = %v, want %v", got, tc.want)
			}

			// Re-running with the generated reservations must be idempotent.
			opsCopy2 := append([]opSpec(nil), tc.ops...)
			_, got2, err := resolveCommandNames(opsCopy2, got)
			if err != nil {
				t.Fatalf("second resolveCommandNames() error = %v", err)
			}
			if !maps.Equal(got2, got) {
				t.Fatalf("second run not idempotent: got %v, want %v", got2, got)
			}
		})
	}
}

func TestLoadCommandReservations(t *testing.T) {
	dir := t.TempDir()
	validPath := filepath.Join(dir, "valid.json")
	if err := os.WriteFile(validPath, []byte(`{"GET /a@v1":"mdm a get"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	corruptPath := filepath.Join(dir, "corrupt.json")
	if err := os.WriteFile(corruptPath, []byte(`{not json`), 0o600); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name    string
		path    string
		want    map[string]string
		wantErr bool
	}{
		{name: "empty_path_error", path: "", wantErr: true},
		{name: "missing_file_returns_empty", path: filepath.Join(dir, "missing.json"), want: map[string]string{}},
		{name: "success", path: validPath, want: map[string]string{"GET /a@v1": "mdm a get"}},
		{name: "malformed_json_error", path: corruptPath, wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := loadCommandReservations(tc.path)
			if (err != nil) != tc.wantErr {
				t.Fatalf("loadCommandReservations() error = %v, wantErr %v", err, tc.wantErr)
			}
			if tc.wantErr {
				return
			}
			if !maps.Equal(got, tc.want) {
				t.Fatalf("loadCommandReservations() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestGenerate(t *testing.T) {
	dir := t.TempDir()
	specDir := filepath.Join(dir, "specs")
	outDir := filepath.Join(dir, "gen")
	if err := os.MkdirAll(specDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Plant a stale file to verify generate() cleans it up.
	staleFile := filepath.Join(outDir, "stale.go")
	if err := os.WriteFile(staleFile, []byte("package gen\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	v1Spec := `{
		"swagger": "2.0",
		"info": {"version": "1"},
		"basePath": "/api/mdm",
		"paths": {
			"/devices/search": {
				"get": {
					"tags": ["Devices"],
					"summary": "Search V1",
					"produces": ["application/json;version=1"],
					"parameters": [
						{"name": "page", "in": "query", "type": "integer", "required": false}
					]
				}
			}
		}
	}`
	v2Spec := `{
		"swagger": "2.0",
		"info": {"version": "2"},
		"basePath": "/api/mdm",
		"paths": {
			"/devices/search": {
				"get": {
					"tags": ["DevicesV2"],
					"summary": "Search V2",
					"produces": ["application/json;version=2"],
					"parameters": [
						{"name": "page", "in": "query", "type": "integer", "required": false}
					]
				}
			}
		}
	}`
	manifest := `{
		"product": "uem",
		"release": "2607",
		"specs": [
			{"group": "mdm", "version": "1", "file": "mdmv1.json"},
			{"group": "mdm", "version": "2", "file": "mdmv2.json"}
		]
	}`

	if err := os.WriteFile(filepath.Join(specDir, "mdmv1.json"), []byte(v1Spec), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(specDir, "mdmv2.json"), []byte(v2Spec), 0o644); err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(specDir, "manifest.json")
	if err := os.WriteFile(manifestPath, []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}

	reservationsPath := filepath.Join(specDir, "command_map.json")
	if err := generate(manifestPath, outDir, reservationsPath); err != nil {
		t.Fatalf("generate() unexpected error: %v", err)
	}

	if _, err := os.Stat(staleFile); !os.IsNotExist(err) {
		t.Fatalf("expected stale.go to be removed")
	}

	reservedBytes, err := os.ReadFile(reservationsPath)
	if err != nil {
		t.Fatalf("reading command_map.json: %v", err)
	}
	for _, want := range []string{`"GET /mdm/devices/search@v1": "mdm devices get-search"`, `"GET /mdm/devices/search@v2": "mdm devices get-search-v2"`} {
		if !strings.Contains(string(reservedBytes), want) {
			t.Errorf("command_map.json missing %q\n%s", want, string(reservedBytes))
		}
	}

	genFile, err := os.ReadFile(filepath.Join(outDir, "uem_mdm.go"))
	if err != nil {
		t.Fatalf("reading uem_mdm.go: %v", err)
	}
	src := string(genFile)
	for _, want := range []string{`Use:          "get-search"`, `Use:          "get-search-v2"`, `Accept:       "application/json;version=2"`} {
		if !strings.Contains(src, want) {
			t.Errorf("uem_mdm.go missing %q\n%s", want, src)
		}
	}

	// Re-run with a custom reservation override to verify existing reservations are honored.
	if err := os.WriteFile(reservationsPath, []byte(`{"GET /mdm/devices/search@v1":"mdm devices list"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := generate(manifestPath, outDir, reservationsPath); err != nil {
		t.Fatalf("second generate() unexpected error: %v", err)
	}
	genFile2, err := os.ReadFile(filepath.Join(outDir, "uem_mdm.go"))
	if err != nil {
		t.Fatalf("reading uem_mdm.go after lock: %v", err)
	}
	if !strings.Contains(string(genFile2), `Use:          "list"`) {
		t.Errorf("locked command name not applied:\n%s", string(genFile2))
	}
}
