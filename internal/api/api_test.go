package api

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClient_Execute(t *testing.T) {
	var (
		gotMethod      string
		gotPath        string
		gotQuery       string
		gotAccept      string
		gotContentType string
		gotBody        string
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.RawPath
		if gotPath == "" {
			gotPath = r.URL.Path
		}
		gotQuery = r.URL.RawQuery
		gotAccept = r.Header.Get("Accept")
		gotContentType = r.Header.Get("Content-Type")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	var errBuf bytes.Buffer
	client := &Client{
		BaseURL:    srv.URL + "/API",
		HTTPClient: srv.Client(),
		Verbose:    true,
		ErrOut:     &errBuf,
	}

	op := Operation{
		Method:       http.MethodPost,
		PathTemplate: "/mdm/devices/{deviceUuid}/commands/{commandName}",
		Accept:       "application/json;version=3",
		ContentType:  "application/json",
		HasBody:      true,
	}

	status, respBody, err := client.Execute(context.Background(), op, RequestInput{
		PathParams:  map[string]string{"deviceUuid": "abc-123", "commandName": "DeviceQuery"},
		QueryParams: map[string]string{"dryrun": "true"},
		Body:        strings.NewReader(`{"note":"hi"}`),
	})
	if err != nil {
		t.Fatalf("Execute() unexpected error: %v", err)
	}
	if status != http.StatusOK || string(respBody) != `{"ok":true}` {
		t.Fatalf("Execute() = (%d, %q), want (200, {\"ok\":true})", status, string(respBody))
	}
	if gotMethod != http.MethodPost {
		t.Errorf("method = %q, want POST", gotMethod)
	}
	if gotPath != "/API/mdm/devices/abc-123/commands/DeviceQuery" {
		t.Errorf("path = %q", gotPath)
	}
	if gotQuery != "dryrun=true" {
		t.Errorf("query = %q, want dryrun=true", gotQuery)
	}
	if gotAccept != "application/json;version=3" {
		t.Errorf("Accept = %q, want application/json;version=3", gotAccept)
	}
	if gotContentType != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", gotContentType)
	}
	if gotBody != `{"note":"hi"}` {
		t.Errorf("body = %q", gotBody)
	}
	if !strings.Contains(errBuf.String(), "Accept: application/json;version=3") {
		t.Errorf("verbose output missing Accept header: %q", errBuf.String())
	}
}

func TestClient_Execute_UnresolvedPathParam(t *testing.T) {
	client := &Client{BaseURL: "https://example.awmdm.com/API"}
	op := Operation{
		Method:       http.MethodGet,
		PathTemplate: "/mdm/devices/{id}",
	}
	if _, _, err := client.Execute(context.Background(), op, RequestInput{}); err == nil {
		t.Fatal("expected error for unresolved path parameter, got nil")
	}
}

func TestResolveBody(t *testing.T) {
	tmpFile := filepath.Join(t.TempDir(), "payload.json")
	if err := os.WriteFile(tmpFile, []byte(`{"from":"file"}`), 0o600); err != nil {
		t.Fatalf("WriteFile error: %v", err)
	}

	tests := []struct {
		name    string
		spec    string
		stdin   string
		want    string
		wantNil bool
		wantErr bool
	}{
		{name: "empty", spec: "", wantNil: true},
		{name: "inline", spec: `{"a":1}`, want: `{"a":1}`},
		{name: "stdin", spec: "-", stdin: `{"from":"stdin"}`, want: `{"from":"stdin"}`},
		{name: "file", spec: "@" + tmpFile, want: `{"from":"file"}`},
		{name: "missing_file", spec: "@" + tmpFile + ".missing", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r, err := ResolveBody(tc.spec, strings.NewReader(tc.stdin))
			if tc.wantErr {
				if err == nil {
					t.Fatal("ResolveBody expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("ResolveBody unexpected error: %v", err)
			}
			if tc.wantNil {
				if r != nil {
					t.Fatalf("ResolveBody = %v, want nil", r)
				}
				return
			}
			got, _ := io.ReadAll(r)
			if string(got) != tc.want {
				t.Fatalf("ResolveBody body = %q, want %q", string(got), tc.want)
			}
		})
	}
}
