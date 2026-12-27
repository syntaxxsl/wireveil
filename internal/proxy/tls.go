package proxy

import (
	"crypto/tls"
	"net"

	"wireveil/internal/ca"
)

// tlsServer wraps a raw TCP connection in TLS using a leaf cert for host.
func tlsServer(conn net.Conn, rootCA *ca.CA, host string) *tls.Conn {
	return tls.Server(conn, &tls.Config{
		GetCertificate: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
			return rootCA.GetCertificate(host)
		},
	})
}
