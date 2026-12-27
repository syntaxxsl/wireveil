package ca

import (
	"crypto/x509"
	"os"
	"path/filepath"
	"testing"
)

func TestNewGeneratesAndLoadsCA(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ca")
	c, err := New(dir)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := os.Stat(c.CertPath()); err != nil {
		t.Fatalf("cert file missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "ca.key")); err != nil {
		t.Fatalf("key file missing: %v", err)
	}
	if !c.Cert.IsCA {
		t.Fatal("root certificate is not a CA")
	}

	// Reloading from disk should succeed and keep the same serial.
	c2, err := New(dir)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if c2.Cert.SerialNumber.Cmp(c.Cert.SerialNumber) != 0 {
		t.Fatal("reloaded CA serial differs")
	}
}

func TestGetCertificateSignsLeaf(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ca")
	c, err := New(dir)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	cert, err := c.GetCertificate("example.com")
	if err != nil {
		t.Fatalf("GetCertificate: %v", err)
	}
	if len(cert.Certificate) == 0 {
		t.Fatal("empty certificate chain")
	}

	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		t.Fatalf("parse leaf: %v", err)
	}
	if len(leaf.DNSNames) != 1 || leaf.DNSNames[0] != "example.com" {
		t.Fatalf("unexpected SANs: %v", leaf.DNSNames)
	}

	pool := x509.NewCertPool()
	pool.AddCert(c.Cert)
	if _, err := leaf.Verify(x509.VerifyOptions{DNSName: "example.com", Roots: pool}); err != nil {
		t.Fatalf("leaf verification failed: %v", err)
	}

	// IP host handling.
	ipCert, err := c.GetCertificate("127.0.0.1")
	if err != nil {
		t.Fatalf("GetCertificate IP: %v", err)
	}
	ipLeaf, _ := x509.ParseCertificate(ipCert.Certificate[0])
	if len(ipLeaf.IPAddresses) != 1 {
		t.Fatalf("expected IP SAN, got %v", ipLeaf.IPAddresses)
	}

	// Cache returns the same pointer.
	cert2, _ := c.GetCertificate("example.com")
	if cert != cert2 {
		t.Fatal("certificate cache did not return cached entry")
	}
}
