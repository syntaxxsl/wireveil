package proxy

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"wireveil/internal/ca"
	"wireveil/internal/store"
	"wireveil/internal/transaction"
)

func freePort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	return addr
}

func startProxy(t *testing.T) (*Proxy, *ca.CA, *store.Store, <-chan *transaction.Transaction, context.CancelFunc) {
	t.Helper()
	dir := t.TempDir()
	rootCA, err := ca.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	st := store.New(100)
	txChan := make(chan *transaction.Transaction, 64)
	addr := freePort(t)
	p := New(addr, rootCA, st, txChan, false)
	ctx, cancel := context.WithCancel(context.Background())
	go func() { _ = p.Start(ctx) }()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", addr, 100*time.Millisecond)
		if err == nil {
			conn.Close()
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Cleanup(func() { cancel(); time.Sleep(50 * time.Millisecond) })
	return p, rootCA, st, txChan, cancel
}

func newProxyClient(proxyAddr string, rootCA *ca.CA, https bool) *http.Client {
	transport := &http.Transport{
		Proxy: func(*http.Request) (*url.URL, error) {
			return url.Parse("http://" + proxyAddr)
		},
	}
	if https {
		pool := rootCA.CertPool()
		transport.TLSClientConfig = &tls.Config{RootCAs: pool}
	}
	return &http.Client{Transport: transport, Timeout: 5 * time.Second}
}

func waitForTx(t *testing.T, txChan <-chan *transaction.Transaction) *transaction.Transaction {
	t.Helper()
	select {
	case tx := <-txChan:
		return tx
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for transaction")
		return nil
	}
}

func TestHTTPProxy(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/hello" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		w.Header().Set("X-Test", "ok")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("hello world"))
	}))
	defer upstream.Close()

	p, _, st, txChan, _ := startProxy(t)
	client := newProxyClient(p.Addr, nil, false)

	resp, err := client.Get(upstream.URL + "/hello")
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "hello world" {
		t.Fatalf("unexpected body: %s", body)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("unexpected status: %d", resp.StatusCode)
	}
	if resp.Header.Get("X-Test") != "ok" {
		t.Fatal("response header not forwarded")
	}

	tx := waitForTx(t, txChan)
	if tx.Method != http.MethodGet {
		t.Fatalf("unexpected method: %s", tx.Method)
	}
	if tx.StatusCode != http.StatusOK {
		t.Fatalf("unexpected tx status: %d", tx.StatusCode)
	}
	if st.Count() != 1 {
		t.Fatalf("expected 1 stored transaction, got %d", st.Count())
	}
}

func TestHTTPSProxy(t *testing.T) {
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("secure hello"))
	}))
	defer upstream.Close()

	p, rootCA, _, txChan, _ := startProxy(t)
	client := newProxyClient(p.Addr, rootCA, true)

	resp, err := client.Get(upstream.URL + "/secure")
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "secure hello" {
		t.Fatalf("unexpected body: %s", body)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("unexpected status: %d", resp.StatusCode)
	}

	tx := waitForTx(t, txChan)
	if tx.StatusCode != http.StatusOK {
		t.Fatalf("unexpected tx status: %d", tx.StatusCode)
	}
	if string(tx.ResponseBody) != "secure hello" {
		t.Fatalf("unexpected stored body: %s", tx.ResponseBody)
	}
}
