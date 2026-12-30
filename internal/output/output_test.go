package output

import (
	"bytes"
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
			name:       "pretty_json",
			statusCode: 200,
			body:       `{"a":1}`,
			wantOut:    "{\n  \"a\": 1\n}\n",
		},
		{
			name:       "raw_json",
			statusCode: 200,
			body:       `{"a":1}`,
			raw:        true,
			wantOut:    `{"a":1}`,
		},
		{
			name:       "non_json_body",
			statusCode: 200,
			body:       "plain text",
			wantOut:    "plain text",
		},
		{
			name:       "empty_body",
			statusCode: 204,
			body:       "",
			wantOut:    "",
		},
		{
			name:       "http_error_status",
			statusCode: 406,
			body:       `{"errorCode":1001}`,
			wantErr:    true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			err := PrintResponse(&buf, tc.statusCode, []byte(tc.body), tc.raw)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("PrintResponse expected error, got nil")
				}
				if !strings.Contains(err.Error(), "HTTP 406") {
					t.Fatalf("error = %q, want HTTP 406", err.Error())
				}
				return
			}
			if err != nil {
				t.Fatalf("PrintResponse unexpected error: %v", err)
			}
			if buf.String() != tc.wantOut {
				t.Fatalf("output = %q, want %q", buf.String(), tc.wantOut)
			}
		})
	}
}
