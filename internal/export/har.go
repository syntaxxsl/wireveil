package export

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"time"

	"wireveil/internal/transaction"
)

type harCreator struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type harHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type harContent struct {
	Size     int    `json:"size"`
	MimeType string `json:"mimeType"`
	Text     string `json:"text"`
	Encoding string `json:"encoding,omitempty"`
}

type harRequest struct {
	Method      string       `json:"method"`
	URL         string       `json:"url"`
	HTTPVersion string       `json:"httpVersion"`
	Headers     []harHeader  `json:"headers"`
	QueryString []harHeader  `json:"queryString"`
	Cookies     []any        `json:"cookies"`
	HeadersSize int          `json:"headersSize"`
	BodySize    int          `json:"bodySize"`
	PostData    *harPostData `json:"postData,omitempty"`
}

type harPostData struct {
	MimeType string `json:"mimeType"`
	Text     string `json:"text"`
}

type harResponse struct {
	Status      int         `json:"status"`
	StatusText  string      `json:"statusText"`
	HTTPVersion string      `json:"httpVersion"`
	Headers     []harHeader `json:"headers"`
	Cookies     []any       `json:"cookies"`
	Content     harContent  `json:"content"`
	RedirectURL string      `json:"redirectURL"`
	HeadersSize int         `json:"headersSize"`
	BodySize    int         `json:"bodySize"`
}

type harTimings struct {
	Send    int `json:"send"`
	Wait    int `json:"wait"`
	Receive int `json:"receive"`
}

type harEntry struct {
	StartedDateTime string      `json:"startedDateTime"`
	Time            int64       `json:"time"`
	Request         harRequest  `json:"request"`
	Response        harResponse `json:"response"`
	Timings         harTimings  `json:"timings"`
}

type harLog struct {
	Version string     `json:"version"`
	Creator harCreator `json:"creator"`
	Entries []harEntry `json:"entries"`
}

// ExportHAR writes transactions to a HAR 1.2 file in the current directory.
// It returns the filename.
func ExportHAR(txs []*transaction.Transaction) (string, error) {
	entries := make([]harEntry, 0, len(txs))
	for _, tx := range txs {
		reqHeaders := make([]harHeader, 0, len(tx.RequestHeaders))
		for k, vals := range tx.RequestHeaders {
			for _, v := range vals {
				reqHeaders = append(reqHeaders, harHeader{Name: k, Value: v})
			}
		}
		respHeaders := make([]harHeader, 0, len(tx.ResponseHeaders))
		for k, vals := range tx.ResponseHeaders {
			for _, v := range vals {
				respHeaders = append(respHeaders, harHeader{Name: k, Value: v})
			}
		}

		reqMime := headerValue(tx.RequestHeaders, "Content-Type")
		if reqMime == "" {
			reqMime = "application/octet-stream"
		}
		respMime := headerValue(tx.ResponseHeaders, "Content-Type")
		if respMime == "" {
			respMime = "application/octet-stream"
		}

		entry := harEntry{
			StartedDateTime: tx.Timestamp.UTC().Format(time.RFC3339Nano),
			Time:            tx.Duration.Milliseconds(),
			Request: harRequest{
				Method:      tx.Method,
				URL:         tx.URL,
				HTTPVersion: "HTTP/1.1",
				Headers:     reqHeaders,
				QueryString: []harHeader{},
				Cookies:     []any{},
				HeadersSize: -1,
				BodySize:    len(tx.RequestBody),
			},
			Response: harResponse{
				Status:      tx.StatusCode,
				StatusText:  httpStatusText(tx.StatusCode),
				HTTPVersion: "HTTP/1.1",
				Headers:     respHeaders,
				Cookies:     []any{},
				Content: harContent{
					Size:     len(tx.ResponseBody),
					MimeType: respMime,
				},
				RedirectURL: "",
				HeadersSize: -1,
				BodySize:    len(tx.ResponseBody),
			},
			Timings: harTimings{
				Send:    0,
				Wait:    int(tx.Duration.Milliseconds()),
				Receive: 0,
			},
		}
		entry.Response.Content.Text, entry.Response.Content.Encoding = bodyContent(tx.ResponseBody)
		if len(tx.RequestBody) > 0 {
			entry.Request.PostData = &harPostData{
				MimeType: reqMime,
				Text:     bodyText(tx.RequestBody),
			}
		}
		entries = append(entries, entry)
	}

	log := harLog{
		Version: "1.2",
		Creator: harCreator{Name: "WireVeil", Version: "1.0"},
		Entries: entries,
	}
	if log.Entries == nil {
		log.Entries = []harEntry{}
	}

	file := struct {
		Log harLog `json:"log"`
	}{Log: log}

	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return "", err
	}

	filename := "wireveil-capture-" + time.Now().Format("20060102-150405") + ".har"
	if err := os.WriteFile(filename, data, 0o644); err != nil {
		return "", err
	}
	return filename, nil
}

func headerValue(h map[string][]string, key string) string {
	for k, vals := range h {
		if eqFold(k, key) && len(vals) > 0 {
			return vals[0]
		}
	}
	return ""
}

func eqFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		ca, cb := a[i], b[i]
		if ca >= 'A' && ca <= 'Z' {
			ca += 32
		}
		if cb >= 'A' && cb <= 'Z' {
			cb += 32
		}
		if ca != cb {
			return false
		}
	}
	return true
}

func bodyContent(body []byte) (string, string) {
	for _, b := range body {
		if b < 0x20 && b != '\n' && b != '\r' && b != '\t' {
			return base64.StdEncoding.EncodeToString(body), "base64"
		}
	}
	return string(body), ""
}

func bodyText(body []byte) string {
	text, _ := bodyContent(body)
	return text
}

func httpStatusText(code int) string {
	// reuse minimal
	switch code {
	case 200:
		return "OK"
	case 201:
		return "Created"
	case 204:
		return "No Content"
	case 301:
		return "Moved Permanently"
	case 302:
		return "Found"
	case 400:
		return "Bad Request"
	case 401:
		return "Unauthorized"
	case 403:
		return "Forbidden"
	case 404:
		return "Not Found"
	case 500:
		return "Internal Server Error"
	case 502:
		return "Bad Gateway"
	case 503:
		return "Service Unavailable"
	default:
		return ""
	}
}
