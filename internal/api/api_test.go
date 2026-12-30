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
	tests := []struct {
		name            string
		op              Operation
		cfg             RequestConfig
		verbose         bool
		wantPath        string
		wantQuery       string
		wantAccept      string
		wantContentType string
		wantBody        string
		wantErr         bool
	}{
		{
			name: "success",
			op: Operation{
				Method:       http.MethodPost,
				PathTemplate: "/mdm/devices/{deviceUuid}/commands/{commandName}",
				Accept:       "application/json;version=3",
				ContentType:  "application/json",
				HasBody:      true,
			},
			cfg: RequestConfig{
				PathParams:  map[string]string{"deviceUuid": "abc-123", "commandName": "DeviceQuery"},
				QueryParams: map[string]string{"dryrun": "true"},
				Body:        strings.NewReader(`{"note":"hi"}`),
			},
			verbose:         true,
			wantPath:        "/API/mdm/devices/abc-123/commands/DeviceQuery",
			wantQuery:       "dryrun=true",
			wantAccept:      "application/json;version=3",
			wantContentType: "application/json",
			wantBody:        `{"note":"hi"}`,
		},
		{
			name: "header_overrides_applied",
			op: Operation{
				Method:       http.MethodPost,
				PathTemplate: "/system/scim/v2/Users",
				Accept:       "application/json;version=2",
				ContentType:  "application/json",
				HasBody:      true,
			},
			cfg: RequestConfig{
				Body:        strings.NewReader(`{}`),
				Accept:      "application/scim+json;version=2",
				ContentType: "application/scim+json",
			},
			wantPath:        "/API/system/scim/v2/Users",
			wantAccept:      "application/scim+json;version=2",
			wantContentType: "application/scim+json",
			wantBody:        `{}`,
		},
		{
			name: "unresolved_path_param_error",
			op: Operation{
				Method:       http.MethodGet,
				PathTemplate: "/mdm/devices/{id}",
			},
			wantErr: true,
		},
		{
			name: "empty_path_param_error",
			op: Operation{
				Method:       http.MethodGet,
				PathTemplate: "/mdm/devices/{id}",
			},
			cfg: RequestConfig{
				PathParams: map[string]string{"id": ""},
			},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var gotPath, gotQuery, gotAccept, gotContentType, gotBody string
			srv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotPath = r.URL.Path
				gotQuery = r.URL.RawQuery
				gotAccept = r.Header.Get("Accept")
				gotContentType = r.Header.Get("Content-Type")
				b, _ := io.ReadAll(r.Body)
				gotBody = string(b)
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"ok":true}`))
			}))

			httpClient := srv.Client()
			var errBuf bytes.Buffer
			client := &Client{
				BaseURL:    srv.URL + "/API",
				HTTPClient: httpClient,
				Verbose:    tc.verbose,
				ErrOut:     &errBuf,
			}

			status, respBody, err := client.Execute(context.Background(), tc.op, tc.cfg)
			if (err != nil) != tc.wantErr {
				t.Fatalf("Execute() error = %v, wantErr %v", err, tc.wantErr)
			}
			if tc.wantErr {
				return
			}
			if status != http.StatusOK || string(respBody) != `{"ok":true}` {
				t.Fatalf("Execute() = (%d, %q), want (200, {\"ok\":true})", status, string(respBody))
			}
			if gotPath != tc.wantPath {
				t.Errorf("path = %q, want %q", gotPath, tc.wantPath)
			}
			if gotQuery != tc.wantQuery {
				t.Errorf("query = %q, want %q", gotQuery, tc.wantQuery)
			}
			if gotAccept != tc.wantAccept {
				t.Errorf("Accept = %q, want %q", gotAccept, tc.wantAccept)
			}
			if gotContentType != tc.wantContentType {
				t.Errorf("Content-Type = %q, want %q", gotContentType, tc.wantContentType)
			}
			if gotBody != tc.wantBody {
				t.Errorf("body = %q, want %q", gotBody, tc.wantBody)
			}
			if tc.verbose && !strings.Contains(errBuf.String(), "Accept: "+tc.wantAccept) {
				t.Errorf("verbose output missing Accept header: %q", errBuf.String())
			}
		})
	}
}

func TestClient_BuildRequest(t *testing.T) {
	tests := []struct {
		name            string
		op              Operation
		cfg             RequestConfig
		wantMethod      string
		wantURL         string
		wantAccept      string
		wantContentType string
		wantErr         bool
	}{
		{
			name: "success",
			op: Operation{
				Method:       http.MethodPut,
				PathTemplate: "/mdm/profiles/{profileUuid}",
				Accept:       "application/json;version=3",
				ContentType:  "application/json",
				HasBody:      true,
			},
			cfg: RequestConfig{
				PathParams:  map[string]string{"profileUuid": "abc-123"},
				QueryParams: map[string]string{"force": "true"},
				Body:        strings.NewReader(`{"Name":"WiFi"}`),
			},
			wantMethod:      http.MethodPut,
			wantURL:         "https://as1831.awmdm.com/API/mdm/profiles/abc-123?force=true",
			wantAccept:      "application/json;version=3",
			wantContentType: "application/json",
		},
		{
			name: "default_headers_when_body_present",
			op: Operation{
				Method:       http.MethodPost,
				PathTemplate: "/mdm/profiles",
			},
			cfg: RequestConfig{
				Body: strings.NewReader(`{}`),
			},
			wantMethod:      http.MethodPost,
			wantURL:         "https://as1831.awmdm.com/API/mdm/profiles",
			wantAccept:      "application/json",
			wantContentType: "application/json",
		},
		{
			name: "nil_body_omits_content_type",
			op: Operation{
				Method:       http.MethodGet,
				PathTemplate: "/mdm/profiles",
			},
			wantMethod: http.MethodGet,
			wantURL:    "https://as1831.awmdm.com/API/mdm/profiles",
			wantAccept: "application/json",
		},
		{
			name: "header_overrides_applied",
			op: Operation{
				Method:       http.MethodPost,
				PathTemplate: "/system/scim/v2/Users",
				Accept:       "application/json;version=2",
				ContentType:  "application/json",
				HasBody:      true,
			},
			cfg: RequestConfig{
				Body:        strings.NewReader(`{}`),
				Accept:      "application/scim+json;version=2",
				ContentType: "application/scim+json",
			},
			wantMethod:      http.MethodPost,
			wantURL:         "https://as1831.awmdm.com/API/system/scim/v2/Users",
			wantAccept:      "application/scim+json;version=2",
			wantContentType: "application/scim+json",
		},
		{
			name: "unresolved_path_param_error",
			op: Operation{
				Method:       http.MethodGet,
				PathTemplate: "/mdm/profiles/{profileUuid}",
			},
			wantErr: true,
		},
	}

	client := &Client{BaseURL: "https://as1831.awmdm.com/API"}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req, err := client.BuildRequest(context.Background(), tc.op, tc.cfg)
			if (err != nil) != tc.wantErr {
				t.Fatalf("BuildRequest() error = %v, wantErr %v", err, tc.wantErr)
			}
			if tc.wantErr {
				return
			}
			if req.Method != tc.wantMethod {
				t.Errorf("Method = %q, want %q", req.Method, tc.wantMethod)
			}
			if req.URL.String() != tc.wantURL {
				t.Errorf("URL = %q, want %q", req.URL.String(), tc.wantURL)
			}
			if got := req.Header.Get("Accept"); got != tc.wantAccept {
				t.Errorf("Accept = %q, want %q", got, tc.wantAccept)
			}
			if got := req.Header.Get("Content-Type"); got != tc.wantContentType {
				t.Errorf("Content-Type = %q, want %q", got, tc.wantContentType)
			}
		})
	}
}

func TestResolveBody(t *testing.T) {
	tmpFile := filepath.Join(t.TempDir(), "payload.json")
	if err := os.WriteFile(tmpFile, []byte(`{"from":"file"}`), 0o600); err != nil {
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
		{name: "at_prefix_reads_file", rawBody: "@" + tmpFile, want: `{"from":"file"}`},
		{name: "missing_file_error", rawBody: "@" + tmpFile + ".missing", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r, err := ResolveBody(tc.rawBody, strings.NewReader(tc.stdin))
			if (err != nil) != tc.wantErr {
				t.Fatalf("ResolveBody() error = %v, wantErr %v", err, tc.wantErr)
			}
			if tc.wantErr {
				return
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
