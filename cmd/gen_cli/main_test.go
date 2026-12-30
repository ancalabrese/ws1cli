package main

import (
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
			name:     "preserves_path_params",
			method:   "delete",
			fullPath: "/mdm/devices/{id}",
			group:    "mdm",
			subgroup: "devices",
			want:     "delete-id",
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

	if err := generate(manifestPath, outDir); err != nil {
		t.Fatalf("generate() unexpected error: %v", err)
	}

	if _, err := os.Stat(staleFile); !os.IsNotExist(err) {
		t.Fatalf("expected stale.go to be removed")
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
}
