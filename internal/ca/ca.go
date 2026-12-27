package ca

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"container/list"
)

// CA is a local root certificate authority used for MITM TLS interception.
type CA struct {
	Dir     string
	Cert    *x509.Certificate
	Key     *ecdsa.PrivateKey
	CertPEM []byte
	KeyPEM  []byte

	mu    sync.Mutex
	cache *certCache
}

type cacheEntry struct {
	host string
	cert *tls.Certificate
}

type certCache struct {
	mu    sync.Mutex
	max   int
	list  *list.List
	items map[string]*list.Element
}

func newCertCache(max int) *certCache {
	if max <= 0 {
		max = 1024
	}
	return &certCache{max: max, list: list.New(), items: make(map[string]*list.Element)}
}

func (c *certCache) get(host string) (*tls.Certificate, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[host]; ok {
		c.list.MoveToFront(el)
		return el.Value.(*cacheEntry).cert, true
	}
	return nil, false
}

func (c *certCache) add(host string, cert *tls.Certificate) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[host]; ok {
		c.list.MoveToFront(el)
		el.Value.(*cacheEntry).cert = cert
		return
	}
	if c.list.Len() >= c.max {
		if oldest := c.list.Back(); oldest != nil {
			c.list.Remove(oldest)
			delete(c.items, oldest.Value.(*cacheEntry).host)
		}
	}
	el := c.list.PushFront(&cacheEntry{host: host, cert: cert})
	c.items[host] = el
}

// ExpandHome expands a leading ~ in a path.
func ExpandHome(path string) string {
	if strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err == nil {
			return filepath.Join(home, path[2:])
		}
	}
	return path
}

// New loads an existing CA from caDir or generates one on first run.
func New(caDir string) (*CA, error) {
	caDir = ExpandHome(caDir)
	if err := os.MkdirAll(caDir, 0o700); err != nil {
		return nil, fmt.Errorf("create ca dir: %w", err)
	}

	certPath := filepath.Join(caDir, "ca.crt")
	keyPath := filepath.Join(caDir, "ca.key")

	if _, err := os.Stat(certPath); err == nil {
		if _, err := os.Stat(keyPath); err == nil {
			return loadCA(caDir, certPath, keyPath)
		}
	}

	return generateCA(caDir, certPath, keyPath)
}

func loadCA(caDir, certPath, keyPath string) (*CA, error) {
	certPEM, err := os.ReadFile(certPath)
	if err != nil {
		return nil, fmt.Errorf("read ca cert: %w", err)
	}
	keyPEM, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, fmt.Errorf("read ca key: %w", err)
	}

	tlsCert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, fmt.Errorf("parse ca key pair: %w", err)
	}
	x509Cert, err := x509.ParseCertificate(tlsCert.Certificate[0])
	if err != nil {
		return nil, fmt.Errorf("parse ca certificate: %w", err)
	}

	key, ok := tlsCert.PrivateKey.(*ecdsa.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("ca private key is not ECDSA")
	}

	return &CA{
		Dir:     caDir,
		Cert:    x509Cert,
		Key:     key,
		CertPEM: certPEM,
		KeyPEM:  keyPEM,
		cache:   newCertCache(1024),
	}, nil
}

func generateCA(caDir, certPath, keyPath string) (*CA, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate ca key: %w", err)
	}

	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, fmt.Errorf("generate serial: %w", err)
	}

	now := time.Now()
	template := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "WireVeil Root CA", Organization: []string{"WireVeil"}},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(10 * 365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            0,
		MaxPathLenZero:        true,
	}

	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return nil, fmt.Errorf("create ca certificate: %w", err)
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyBytes, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, fmt.Errorf("marshal ca key: %w", err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyBytes})

	if err := os.WriteFile(certPath, certPEM, 0o600); err != nil {
		return nil, fmt.Errorf("write ca cert: %w", err)
	}
	if err := os.WriteFile(keyPath, keyPEM, 0o600); err != nil {
		return nil, fmt.Errorf("write ca key: %w", err)
	}

	x509Cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, fmt.Errorf("parse ca certificate: %w", err)
	}

	return &CA{
		Dir:     caDir,
		Cert:    x509Cert,
		Key:     key,
		CertPEM: certPEM,
		KeyPEM:  keyPEM,
		cache:   newCertCache(1024),
	}, nil
}

// CertPath returns the CA certificate path.
func (c *CA) CertPath() string {
	return filepath.Join(c.Dir, "ca.crt")
}

// GetCertificate returns a cached or newly signed leaf certificate for host.
func (c *CA) GetCertificate(host string) (*tls.Certificate, error) {
	host = stripPort(host)
	if host == "" {
		return nil, fmt.Errorf("empty host")
	}

	if cached, ok := c.cache.get(host); ok {
		return cached, nil
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if cached, ok := c.cache.get(host); ok {
		return cached, nil
	}

	cert, err := c.signHost(host)
	if err != nil {
		return nil, err
	}
	c.cache.add(host, cert)
	return cert, nil
}

func (c *CA) signHost(host string) (*tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate leaf key: %w", err)
	}

	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, fmt.Errorf("generate leaf serial: %w", err)
	}

	now := time.Now()
	template := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: host},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}

	if ip := net.ParseIP(host); ip != nil {
		template.IPAddresses = []net.IP{ip}
	} else {
		template.DNSNames = []string{host}
	}

	der, err := x509.CreateCertificate(rand.Reader, template, c.Cert, &key.PublicKey, c.Key)
	if err != nil {
		return nil, fmt.Errorf("sign leaf certificate: %w", err)
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyBytes, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, fmt.Errorf("marshal leaf key: %w", err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyBytes})

	tlsCert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, fmt.Errorf("parse leaf key pair: %w", err)
	}
	return &tlsCert, nil
}

// CertPool returns a pool containing the root CA certificate.
func (c *CA) CertPool() *x509.CertPool {
	pool := x509.NewCertPool()
	pool.AddCert(c.Cert)
	return pool
}

func stripPort(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		return h
	}
	return host
}

func (c *certCache) get(host string) (*tls.Certificate, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[host]; ok {
		c.list.MoveToFront(el)
		return el.Value.(*cacheEntry).cert, true
	}
	return nil, false
}

func (c *certCache) add(host string, cert *tls.Certificate) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[host]; ok {
		c.list.MoveToFront(el)
		el.Value.(*cacheEntry).cert = cert
		return
	}
	if c.list.Len() >= c.max {
		if oldest := c.list.Back(); oldest != nil {
			c.list.Remove(oldest)
			delete(c.items, oldest.Value.(*cacheEntry).host)
		}
	}
	el := c.list.PushFront(&cacheEntry{host: host, cert: cert})
	c.items[host] = el
}

