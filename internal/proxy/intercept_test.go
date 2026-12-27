package proxy

import (
	"context"
	"net/http"
	"testing"
	"time"

	"wireveil/internal/ca"
	"wireveil/internal/store"
	"wireveil/internal/transaction"
)

func readPending(t *testing.T, txChan <-chan *transaction.Transaction, wantID string) *transaction.Transaction {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case pending := <-txChan:
			if pending.ID == wantID {
				return pending
			}
		case <-deadline:
			t.Fatalf("timeout waiting for pending %s", wantID)
			return nil
		}
	}
}

func TestInterceptForwardAndDrop(t *testing.T) {
	dir := t.TempDir()
	rootCA, _ := ca.New(dir)
	st := store.New(10)
	txChan := make(chan *transaction.Transaction, 10)
	p := New(":0", rootCA, st, txChan, false)
	p.StdoutLogging = false

	req, _ := http.NewRequest("GET", "http://example.com/", nil)

	p.SetIntercept(true)

	// Forward case
	tx := &transaction.Transaction{ID: "pending-1", Method: "GET", URL: "http://example.com/", Host: "example.com"}
	go func() {
		time.Sleep(20 * time.Millisecond)
		pending := readPending(t, txChan, tx.ID)
		p.DecideIntercept(pending.ID, true)
	}()
	ok := p.InterceptRequest(context.Background(), tx, req, nil)
	if !ok {
		t.Fatal("expected forward")
	}
	if tx.Dropped {
		t.Fatal("unexpected dropped")
	}

	// Drop case
	tx2 := &transaction.Transaction{ID: "pending-2", Method: "GET", URL: "http://example.com/", Host: "example.com"}
	go func() {
		time.Sleep(20 * time.Millisecond)
		pending := readPending(t, txChan, tx2.ID)
		p.DecideIntercept(pending.ID, false)
	}()
	ok = p.InterceptRequest(context.Background(), tx2, req, nil)
	if ok {
		t.Fatal("expected drop")
	}
	if !tx2.Dropped {
		t.Fatal("expected dropped flag")
	}

	// Turning intercept off auto-forwards remaining pending.
	p.SetIntercept(true)
	done := make(chan bool, 1)
	go func() {
		tx3 := &transaction.Transaction{ID: "pending-3", Method: "GET", URL: "http://example.com/", Host: "example.com"}
		done <- p.InterceptRequest(context.Background(), tx3, req, nil)
	}()
	time.Sleep(20 * time.Millisecond)
	p.SetIntercept(false)
	select {
	case res := <-done:
		if !res {
			t.Fatal("expected auto-forward")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout")
	}
}
