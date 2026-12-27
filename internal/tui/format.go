package tui

import (
	"encoding/json"
	"net/http"
	"strings"
)

// prettyBody pretty-prints JSON bodies when possible, otherwise returns raw text.
func prettyBody(body []byte, headers http.Header) string {
	if len(body) == 0 {
		return "(empty)"
	}
	ct := ""
	if headers != nil {
		ct = headers.Get("Content-Type")
	}
	trimmed := strings.TrimSpace(string(body))
	if strings.Contains(ct, "application/json") || (len(trimmed) > 0 && (trimmed[0] == '{' || trimmed[0] == '[')) {
		var v any
		if err := json.Unmarshal(body, &v); err == nil {
			out, err := json.MarshalIndent(v, "", "  ")
			if err == nil {
				return string(out)
			}
		}
	}
	return string(body)
}

// headerMap converts http.Header to map for display (already compatible).
func headerMap(h http.Header) map[string][]string {
	return h
}
