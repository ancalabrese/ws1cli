package output

import (
	"bytes"
	"net/http"
	"strings"
	"testing"
)

func TestPrintResponse(t *testing.T) {
	tests := []struct {
		name       string
		statusCode int
		body       string
		raw        bool
		wantOut    string
		wantErr    bool
	}{
		{
			name:       "success",
			statusCode: http.StatusOK,
			body:       `{"a":1}`,
			wantOut:    "{\n  \"a\": 1\n}\n",
		},
		{
			name:       "raw_flag_prints_unformatted",
			statusCode: http.StatusOK,
			body:       `{"a":1}`,
			raw:        true,
			wantOut:    `{"a":1}`,
		},
		{
			name:       "non_json_body_printed_verbatim",
			statusCode: http.StatusOK,
			body:       "plain text",
			wantOut:    "plain text",
		},
		{
			name:       "empty_body_writes_nothing",
			statusCode: http.StatusNoContent,
			body:       "",
			wantOut:    "",
		},
		{
			name:       "non_2xx_status_error",
			statusCode: http.StatusNotAcceptable,
			body:       `{"errorCode":1001}`,
			wantErr:    true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			err := PrintResponse(&buf, tc.statusCode, []byte(tc.body), tc.raw)
			if (err != nil) != tc.wantErr {
				t.Fatalf("PrintResponse() error = %v, wantErr %v", err, tc.wantErr)
			}
			if tc.wantErr {
				if !strings.Contains(err.Error(), "HTTP 406") {
					t.Fatalf("error = %q, want HTTP 406", err.Error())
				}
				return
			}
			if buf.String() != tc.wantOut {
				t.Fatalf("output = %q, want %q", buf.String(), tc.wantOut)
			}
		})
	}
}

func TestPrintDryRun(t *testing.T) {
	tests := []struct {
		name    string
		method  string
		url     string
		headers map[string]string
		body    string
		raw     bool
		wantOut string
	}{
		{
			name:   "success",
			method: http.MethodPut,
			url:    "https://as1831.awmdm.com/API/mdm/profiles/abc-123",
			headers: map[string]string{
				"Content-Type":   "application/json",
				"Accept":         "application/json;version=3",
				"Authorization":  "Bearer <redacted>",
				"aw-tenant-code": "t1",
			},
			body: `{"Name":"WiFi"}`,
			wantOut: "DRY RUN (no request sent)\n" +
				"PUT https://as1831.awmdm.com/API/mdm/profiles/abc-123\n" +
				"Accept: application/json;version=3\n" +
				"Authorization: Bearer <redacted>\n" +
				"Aw-Tenant-Code: t1\n" +
				"Content-Type: application/json\n" +
				"\n" +
				"{\n  \"Name\": \"WiFi\"\n}\n",
		},
		{
			name:   "raw_flag_prints_unformatted_body",
			method: http.MethodPost,
			url:    "https://as1831.awmdm.com/API/mdm/devices/search",
			headers: map[string]string{
				"Accept": "application/json;version=2",
			},
			body: `{"a":1}`,
			raw:  true,
			wantOut: "DRY RUN (no request sent)\n" +
				"POST https://as1831.awmdm.com/API/mdm/devices/search\n" +
				"Accept: application/json;version=2\n" +
				"\n" +
				`{"a":1}`,
		},
		{
			name:   "no_body_omits_trailing_blank_line",
			method: http.MethodGet,
			url:    "https://as1831.awmdm.com/API/mdm/devices/search?platform=Android",
			headers: map[string]string{
				"Accept": "application/json;version=2",
			},
			wantOut: "DRY RUN (no request sent)\n" +
				"GET https://as1831.awmdm.com/API/mdm/devices/search?platform=Android\n" +
				"Accept: application/json;version=2\n",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequest(tc.method, tc.url, nil)
			if err != nil {
				t.Fatalf("NewRequest error: %v", err)
			}
			for k, v := range tc.headers {
				req.Header.Set(k, v)
			}

			var buf bytes.Buffer
			if err := PrintDryRun(&buf, req, []byte(tc.body), tc.raw); err != nil {
				t.Fatalf("PrintDryRun() error = %v", err)
			}
			if buf.String() != tc.wantOut {
				t.Fatalf("output =\n%q\nwant:\n%q", buf.String(), tc.wantOut)
			}
		})
	}
}
