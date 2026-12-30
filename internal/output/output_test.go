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
