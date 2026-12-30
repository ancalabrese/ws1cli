package output

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// PrintResponse validates the HTTP status code and writes body to w.
// When raw is false, valid JSON is pretty-printed with 2-space indentation.
func PrintResponse(w io.Writer, statusCode int, body []byte, raw bool) error {
	if statusCode != 0 && (statusCode < http.StatusOK || statusCode >= http.StatusMultipleChoices) {
		return fmt.Errorf("HTTP %d: %s", statusCode, strings.TrimSpace(string(body)))
	}
	if len(body) == 0 {
		return nil
	}
	if raw {
		_, err := w.Write(body)
		return err
	}
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		_, err = w.Write(body)
		return err
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
