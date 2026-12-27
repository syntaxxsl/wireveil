package proxy

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"

	"wireveil/internal/ca"
	"wireveil/internal/store"
	"wireveil/internal/transaction"
)

// hopByHop headers must not be forwarded blindly.
var hopByHopHeaders = []string{
	"Connection", "Proxy-Connection", "Keep-Alive", "Proxy-Authenticate",
	"Proxy-Authorization", "Te", "Trailer", "Transfer-Encoding", "Upgrade",
}

type Proxy struct {
	Addr          string
	CA            *ca.CA
	Store         *store.Store
	Transactions  chan *transaction.Transaction
	Verbose       bool
	StdoutLogging bool

	intercept *interceptState

	Transport *http.Transport
	server    *http.Server
}

func New(addr string, rootCA *ca.CA, st *store.Store, txChan chan *transaction.Transaction, verbose bool) *Proxy {
	return &Proxy{
		Addr:          addr,
		CA:            rootCA,
		Store:         st,
		Transactions:  txChan,
		Verbose:       verbose,
		StdoutLogging: true,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
	}
}

// tlsConfigInsecure is defined in tlsconfig.go? We'll use crypto/tls directly instead.

func (p *Proxy) Start(ctx context.Context) error {
	p.server = &http.Server{
		Addr:    p.Addr,
		Handler: p,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = p.server.Shutdown(shutdownCtx)
	}()
	err := p.server.ListenAndServe()
	if err == http.ErrServerClosed {
		return nil
	}
	return err
}

func (p *Proxy) Shutdown(ctx context.Context) error {
	if p.server != nil {
		return p.server.Shutdown(ctx)
	}
	return nil
}

func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodConnect {
		// Intercept the CONNECT request itself if enabled.
		if p.InterceptEnabled() {
			tx := &transaction.Transaction{
				ID:             newID(),
				Timestamp:      time.Now(),
				Method:         r.Method,
				URL:            r.Host,
				Host:           hostOnly(r.Host),
				Path:           "",
				RequestHeaders: cloneHeader(r.Header),
			}
			if !p.InterceptRequest(context.Background(), tx, r, nil) {
				http.Error(w, "dropped by WireVeil", http.StatusBadGateway)
				return
			}
		}
		p.handleConnect(w, r)
		return
	}
	p.handleHTTP(w, r)
}

func (p *Proxy) handleHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	reqBody, _ := readBody(r.Body)
	r.Body.Close()

	outURL := r.URL
	if !outURL.IsAbs() {
		outURL = &url.URL{Scheme: "http", Host: r.Host, Path: r.URL.Path, RawQuery: r.URL.RawQuery}
	}

	tx := &transaction.Transaction{
		ID:             newID(),
		Timestamp:      start,
		Method:         r.Method,
		URL:            outURL.String(),
		Host:           hostOnly(r.Host),
		Path:           pathWithQuery(outURL),
		RequestHeaders: cloneHeader(r.Header),
		RequestBody:    reqBody,
	}

	// Intercept mode may pause the request before forwarding.
	if !p.InterceptRequest(context.Background(), tx, r, reqBody) {
		// Dropped: return a clean 502 to the client.
		http.Error(w, "dropped by WireVeil", http.StatusBadGateway)
		return
	}

	outReq, err := http.NewRequest(r.Method, outURL.String(), bytes.NewReader(reqBody))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	copyHeaders(outReq.Header, r.Header)
	outReq.Host = r.Host

	resp, err := p.transport().RoundTrip(outReq)
	duration := time.Since(start)
	tx.Duration = duration

	if err != nil {
		tx.Error = err.Error()
		tx.StatusCode = http.StatusBadGateway
		p.publish(tx)
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}

	respBody, _ := readBody(resp.Body)
	resp.Body.Close()

	tx.StatusCode = resp.StatusCode
	tx.ResponseHeaders = cloneHeader(resp.Header)
	tx.ResponseBody = respBody

	// Write response to client.
	copyHeaders(w.Header(), resp.Header)
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(respBody)

	p.publish(tx)
}

func (p *Proxy) handleConnect(w http.ResponseWriter, r *http.Request) {
	host := r.Host
	hijacker, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "hijacking not supported", http.StatusInternalServerError)
		return
	}
	clientConn, buf, err := hijacker.Hijack()
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}

	_, _ = buf.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n")
	_ = buf.Flush()

	tlsConn := tlsServer(clientConn, p.CA, host)
	if err := tlsConn.Handshake(); err != nil {
		clientConn.Close()
		return
	}
	defer tlsConn.Close()

	reader := bufio.NewReader(tlsConn)
	for {
		req, err := http.ReadRequest(reader)
		if err != nil {
			break
		}

		start := time.Now()
		reqBody, _ := readBody(req.Body)
		req.Body.Close()

		targetURL := &url.URL{Scheme: "https", Host: host, Path: req.URL.Path, RawQuery: req.URL.RawQuery}

		tx := &transaction.Transaction{
			ID:             newID(),
			Timestamp:      start,
			Method:         req.Method,
			URL:            targetURL.String(),
			Host:           hostOnly(host),
			Path:           pathWithQuery(targetURL),
			RequestHeaders: cloneHeader(req.Header),
			RequestBody:    reqBody,
		}

		if !p.InterceptRequest(context.Background(), tx, req, reqBody) {
			writeSimpleResponse(tlsConn, http.StatusBadGateway, "dropped by WireVeil")
			break
		}

		outReq, err := http.NewRequest(req.Method, targetURL.String(), bytes.NewReader(reqBody))
		if err != nil {
			writeSimpleResponse(tlsConn, http.StatusBadRequest, err.Error())
			break
		}
		copyHeaders(outReq.Header, req.Header)
		outReq.Host = hostOnly(host)

		resp, err := p.transport().RoundTrip(outReq)
		duration := time.Since(start)
		tx.Duration = duration

		if err != nil {
			tx.Error = err.Error()
			tx.StatusCode = http.StatusBadGateway
			p.publish(tx)
			writeSimpleResponse(tlsConn, http.StatusBadGateway, err.Error())
			break
		}

		respBody, _ := readBody(resp.Body)
		resp.Body.Close()

		tx.StatusCode = resp.StatusCode
		tx.ResponseHeaders = cloneHeader(resp.Header)
		tx.ResponseBody = respBody

		resp.Body = io.NopCloser(bytes.NewReader(respBody))
		if err := resp.Write(tlsConn); err != nil {
			p.publish(tx)
			break
		}

		p.publish(tx)

		if req.Close || resp.Close {
			break
		}
	}
}

func (p *Proxy) transport() *http.Transport {
	if p.Transport != nil {
		return p.Transport
	}
	return &http.Transport{}
}

func (p *Proxy) publish(tx *transaction.Transaction) {
	if p.Store != nil {
		p.Store.Update(tx)
	}
	if p.Transactions != nil {
		select {
		case p.Transactions <- tx:
		default:
		}
	}
	if p.StdoutLogging {
		line := fmt.Sprintf("[%s] %d %dms %s%s", tx.Method, tx.StatusCode, tx.DurationMs(), tx.Host, tx.Path)
		fmt.Println(line)
	}
}

func readBody(r io.ReadCloser) ([]byte, error) {
	if r == nil {
		return nil, nil
	}
	data, err := io.ReadAll(io.LimitReader(r, transaction.MaxBodyBytes+1))
	_ = r.Close()
	if len(data) > transaction.MaxBodyBytes {
		data = data[:transaction.MaxBodyBytes]
	}
	return data, err
}

func copyHeaders(dst, src http.Header) {
	for k, vv := range src {
		for _, v := range vv {
			dst.Add(k, v)
		}
	}
	for _, h := range hopByHopHeaders {
		dst.Del(h)
	}
}

func cloneHeader(h http.Header) http.Header {
	out := http.Header{}
	for k, vv := range h {
		cp := make([]string, len(vv))
		copy(cp, vv)
		out[k] = cp
	}
	return out
}

func hostOnly(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		return h
	}
	return host
}

func pathWithQuery(u *url.URL) string {
	if u.RawQuery == "" {
		return u.Path
	}
	return u.Path + "?" + u.RawQuery
}

func newID() string {
	return fmt.Sprintf("%d", time.Now().UnixNano())
}

func writeSimpleResponse(w io.Writer, status int, message string) {
	resp := &http.Response{
		StatusCode: status,
		Status:     http.StatusText(status),
		Proto:      "HTTP/1.1",
		ProtoMajor: 1,
		ProtoMinor: 1,
		Header:     http.Header{"Content-Type": []string{"text/plain; charset=utf-8"}},
		Body:       io.NopCloser(bytes.NewBufferString(message)),
	}
	_ = resp.Write(w)
}

// tlsServer and tlsConfigInsecure are implemented in tls.go
