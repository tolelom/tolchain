// Package certgen generates a self-signed CA and node certificate/key
// pairs suitable for mTLS between TOL Chain nodes.
package certgen

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"
)

const (
	// certNotBeforeOffset backdates certificates to tolerate clock skew.
	certNotBeforeOffset  = -1 * time.Hour
	caValidityDuration   = 10 * 365 * 24 * time.Hour
	nodeValidityDuration = 5 * 365 * 24 * time.Hour
)

// Options adds Subject Alternative Names to the node certificate.
type Options struct {
	ExtraIPs []net.IP
	ExtraDNS []string
}

// GenerateAll writes ca.crt, ca.key, <nodeID>.crt and <nodeID>.key (0600)
// into dir. The node certificate is valid for localhost, nodeID and opts.
func GenerateAll(dir, nodeID string, opts *Options) error {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("mkdir %s: %w", dir, err)
	}

	ca, err := issue(caTemplate(), nil)
	if err != nil {
		return fmt.Errorf("CA: %w", err)
	}
	if err := ca.write(dir, "ca"); err != nil {
		return err
	}

	node, err := issue(nodeTemplate(nodeID, opts), ca)
	if err != nil {
		return fmt.Errorf("node: %w", err)
	}
	return node.write(dir, nodeID)
}

func caTemplate() *x509.Certificate {
	return &x509.Certificate{
		Subject:               pkix.Name{CommonName: "TOL Chain CA"},
		NotAfter:              time.Now().Add(caValidityDuration),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		IsCA:                  true,
		BasicConstraintsValid: true,
		MaxPathLen:            0,
		MaxPathLenZero:        true,
	}
}

func nodeTemplate(nodeID string, opts *Options) *x509.Certificate {
	ips := []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback}
	dns := []string{"localhost", nodeID}
	if opts != nil {
		ips = append(ips, opts.ExtraIPs...)
		dns = append(dns, opts.ExtraDNS...)
	}

	return &x509.Certificate{
		Subject:     pkix.Name{CommonName: nodeID},
		NotAfter:    time.Now().Add(nodeValidityDuration),
		KeyUsage:    x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth, x509.ExtKeyUsageServerAuth},
		IPAddresses: ips,
		DNSNames:    dns,
	}
}

type keyPair struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
}

// issue creates a key and its certificate, signed by issuer or, when issuer
// is nil, by the new key itself.
func issue(template *x509.Certificate, issuer *keyPair) (*keyPair, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate key: %w", err)
	}
	template.SerialNumber, err = randomSerial()
	if err != nil {
		return nil, err
	}
	template.NotBefore = time.Now().Add(certNotBeforeOffset)
	if issuer == nil {
		issuer = &keyPair{cert: template, key: key}
	}

	der, err := x509.CreateCertificate(rand.Reader, template, issuer.cert, &key.PublicKey, issuer.key)
	if err != nil {
		return nil, fmt.Errorf("create certificate: %w", err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, fmt.Errorf("parse certificate: %w", err)
	}
	return &keyPair{cert: cert, key: key}, nil
}

func (p *keyPair) write(dir, name string) error {
	if err := writePEM(filepath.Join(dir, name+".crt"), "CERTIFICATE", p.cert.Raw); err != nil {
		return err
	}
	keyDER, err := x509.MarshalECPrivateKey(p.key)
	if err != nil {
		return err
	}
	return writePEM(filepath.Join(dir, name+".key"), "EC PRIVATE KEY", keyDER)
}

func randomSerial() (*big.Int, error) {
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, fmt.Errorf("generate serial: %w", err)
	}
	return serial, nil
}

func writePEM(path, typ string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return fmt.Errorf("create %s: %w", path, err)
	}
	defer func() { _ = f.Close() }()
	if err := pem.Encode(f, &pem.Block{Type: typ, Bytes: data}); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := f.Sync(); err != nil {
		return fmt.Errorf("sync %s: %w", path, err)
	}
	return nil
}
