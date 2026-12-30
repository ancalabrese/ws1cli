package output

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
)

// PrintResponse validates the HTTP status code and writes body to w.
// When raw is false, valid JSON is pretty-printed with 2-space indentation.
func PrintResponse(w io.Writer, statusCode int, body []byte, raw bool) error {
	if statusCode != 0 && (statusCode < http.StatusOK || statusCode >= http.StatusMultipleChoices) {
		return fmt.Errorf("HTTP %d: %s", statusCode, strings.TrimSpace(string(body)))
	}
	return writeBody(w, body, raw)
}

// PrintDryRun writes a preview of req and its optional body to w without sending it.
// Headers are sorted alphabetically, and valid JSON bodies are pretty-printed unless raw is true.
func PrintDryRun(w io.Writer, req *http.Request, body []byte, raw bool) error {
	if _, err := fmt.Fprintf(w, "DRY RUN (no request sent)\n%s %s\n", req.Method, req.URL.String()); err != nil {
		return err
	}

	keys := make([]string, 0, len(req.Header))
	for k := range req.Header {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	for _, k := range keys {
		for _, v := range req.Header[k] {
			if _, err := fmt.Fprintf(w, "%s: %s\n", k, v); err != nil {
				return err
			}
		}
	}

	if len(body) == 0 {
		return nil
	}
	if _, err := fmt.Fprintln(w); err != nil {
		return err
	}
	return writeBody(w, body, raw)
}

func writeBody(w io.Writer, body []byte, raw bool) error {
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
