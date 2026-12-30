package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveBody(t *testing.T) {
	dir := t.TempDir()
	tmpFile := filepath.Join(dir, "payload.json")
	if err := os.WriteFile(tmpFile, []byte(`{"from":"file"}`), 0o600); err != nil {
		t.Fatalf("WriteFile error: %v", err)
	}
	emptyFile := filepath.Join(dir, "empty.json")
	if err := os.WriteFile(emptyFile, nil, 0o600); err != nil {
		t.Fatalf("WriteFile error: %v", err)
	}

	tests := []struct {
		name    string
		rawBody string
		stdin   string
		want    string
		wantNil bool
		wantErr bool
	}{
		{name: "empty_returns_nil", rawBody: "", wantNil: true},
		{name: "success", rawBody: `{"a":1}`, want: `{"a":1}`},
		{name: "dash_reads_stdin", rawBody: "-", stdin: `{"from":"stdin"}`, want: `{"from":"stdin"}`},
		{name: "empty_stdin_returns_empty_non_nil", rawBody: "-", stdin: "", want: ""},
		{name: "at_prefix_reads_file", rawBody: "@" + tmpFile, want: `{"from":"file"}`},
		{name: "empty_file_returns_empty_non_nil", rawBody: "@" + emptyFile, want: ""},
		{name: "missing_file_error", rawBody: "@" + tmpFile + ".missing", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolveBody(tc.rawBody, strings.NewReader(tc.stdin))
			if (err != nil) != tc.wantErr {
				t.Fatalf("resolveBody() error = %v, wantErr %v", err, tc.wantErr)
			}
			if tc.wantErr {
				return
			}
			if tc.wantNil {
				if got != nil {
					t.Fatalf("resolveBody() = %q, want nil", string(got))
				}
				return
			}
			if got == nil {
				t.Fatalf("resolveBody() = nil, want non-nil %q", tc.want)
			}
			if string(got) != tc.want {
				t.Fatalf("resolveBody() = %q, want %q", string(got), tc.want)
			}
		})
	}
}
