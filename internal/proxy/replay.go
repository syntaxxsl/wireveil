package proxy

import (
	"bytes"
	"context"
	"net/http"
	"time"

	"wireveil/internal/transaction"
)

// Replay clones and replays a captured transaction and returns the new one.
// The returned transaction is tagged as replayed and linked to the original.
func (p *Proxy) Replay(ctx context.Context, original *transaction.Transaction) (*transaction.Transaction, error) {
	if original == nil {
		return nil, nil
	}

	req, err := http.NewRequestWithContext(ctx, original.Method, original.URL, bytes.NewReader(original.RequestBody))
	if err != nil {
		return nil, err
	}
	copyHeaders(req.Header, original.RequestHeaders)
	if original.Host != "" {
		req.Host = original.Host
	}

	start := time.Now()
	resp, err := p.transport().RoundTrip(req)
	duration := time.Since(start)

	tx := &transaction.Transaction{
		ID:             newID(),
		Timestamp:      start,
		Method:         original.Method,
		URL:            original.URL,
		Host:           original.Host,
		Path:           original.Path,
		Duration:       duration,
		RequestHeaders: cloneHeader(original.RequestHeaders),
		RequestBody:    append([]byte(nil), original.RequestBody...),
		Replayed:       true,
		ReplayOf:       original.ID,
	}

	if err != nil {
		tx.Error = err.Error()
		tx.StatusCode = http.StatusBadGateway
		p.publish(tx)
		return tx, err
	}

	respBody, _ := readBody(resp.Body)
	resp.Body.Close()

	tx.StatusCode = resp.StatusCode
	tx.ResponseHeaders = cloneHeader(resp.Header)
	tx.ResponseBody = respBody

	p.publish(tx)
	return tx, nil
}

// ReplayAsync runs Replay in a goroutine and sends the result on done.
func (p *Proxy) ReplayAsync(ctx context.Context, original *transaction.Transaction, done func(*transaction.Transaction, error)) {
	go func() {
		tx, err := p.Replay(ctx, original)
		if done != nil {
			done(tx, err)
		}
	}()
}
