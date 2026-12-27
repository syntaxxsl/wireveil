package transaction

import (
	"net/http"
	"time"
)

// MaxBodyBytes is the safe cap for captured request/response bodies.
const MaxBodyBytes = 2 * 1024 * 1024

// Transaction is a single captured HTTP exchange.
type Transaction struct {
	ID              string
	Timestamp       time.Time
	Method          string
	URL             string
	Host            string
	Path            string
	StatusCode      int
	Duration        time.Duration
	RequestHeaders  http.Header
	ResponseHeaders http.Header
	RequestBody     []byte
	ResponseBody    []byte
	Error           string
	Replayed        bool
	ReplayOf        string
	Pending         bool
	Dropped         bool
}

// DurationMs returns the duration in whole milliseconds.
func (t *Transaction) DurationMs() int64 {
	return t.Duration.Milliseconds()
}
