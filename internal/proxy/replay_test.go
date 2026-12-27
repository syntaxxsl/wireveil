package proxy

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"wireveil/internal/ca"
	"wireveil/internal/store"
	"wireveil/internal/transaction"
)

func TestReplayClonesRequest(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		body, _ := io.ReadAll(r.Body)
		if string(body) != "payload" {
			t.Errorf("body = %s", body)
		}
		w.Header().Set("X-Replayed", "yes")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("replayed response"))
	}))
	defer upstream.Close()

	dir := t.TempDir()
	rootCA, _ := ca.New(dir)
	st := store.New(10)
	txChan := make(chan *transaction.Transaction, 10)
	p := New(":0", rootCA, st, txChan, false)
	p.StdoutLogging = false

	original := &transaction.Transaction{
		ID:             "orig-1",
		Method:         http.MethodPost,
		URL:            upstream.URL + "/target",
		Host:           "127.0.0.1",
		Path:           "/target",
		RequestHeaders: map[string][]string{"X-Test": {"ok"}},
		RequestBody:    []byte("payload"),
	}
	st.Add(original)

	newTx, err := p.Replay(context.Background(), original)
	if err != nil {
		t.Fatalf("Replay: %v", err)
	}
	if newTx == nil {
		t.Fatal("nil transaction")
	}
	if !newTx.Replayed {
		t.Fatal("expected replayed=true")
	}
	if newTx.ReplayOf != original.ID {
		t.Fatalf("ReplayOf = %s", newTx.ReplayOf)
	}
	if newTx.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d", newTx.StatusCode)
	}
	if string(newTx.ResponseBody) != "replayed response" {
		t.Fatalf("body = %s", newTx.ResponseBody)
	}
	if st.Count() != 2 {
		t.Fatalf("store count = %d", st.Count())
	}
}
