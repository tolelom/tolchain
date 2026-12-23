package certgen

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func readCertificate(t *testing.T, path string) *x509.Certificate {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(data)
	if block == nil || block.Type != "CERTIFICATE" {
		t.Fatalf("%s: not a certificate PEM", path)
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return cert
}

func TestGenerateAllWritesNodeCertificateSignedByCA(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "certs")
	opts := &Options{ExtraIPs: []net.IP{net.IPv4(10, 0, 0, 7)}, ExtraDNS: []string{"node.example"}}
	if err := GenerateAll(dir, "node-1", opts); err != nil {
		t.Fatal(err)
	}

	ca := readCertificate(t, filepath.Join(dir, "ca.crt"))
	node := readCertificate(t, filepath.Join(dir, "node-1.crt"))

	if !ca.IsCA || !ca.MaxPathLenZero || ca.KeyUsage != x509.KeyUsageCertSign|x509.KeyUsageCRLSign {
		t.Errorf("CA constraints: IsCA=%v MaxPathLenZero=%v KeyUsage=%v", ca.IsCA, ca.MaxPathLenZero, ca.KeyUsage)
	}
	if ca.Subject.CommonName != "TOL Chain CA" || node.Subject.CommonName != "node-1" {
		t.Errorf("common names: %q, %q", ca.Subject.CommonName, node.Subject.CommonName)
	}
	if node.IsCA || node.KeyUsage != x509.KeyUsageDigitalSignature|x509.KeyUsageKeyEncipherment {
		t.Errorf("node constraints: IsCA=%v KeyUsage=%v", node.IsCA, node.KeyUsage)
	}
	if ca.SerialNumber.Cmp(node.SerialNumber) == 0 {
		t.Error("CA and node certificates share a serial number")
	}

	roots := x509.NewCertPool()
	roots.AddCert(ca)
	for _, name := range []string{"localhost", "node-1", "node.example", "127.0.0.1", "::1", "10.0.0.7"} {
		for _, usage := range []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth, x509.ExtKeyUsageServerAuth} {
			options := x509.VerifyOptions{DNSName: name, Roots: roots, KeyUsages: []x509.ExtKeyUsage{usage}}
			if _, err := node.Verify(options); err != nil {
				t.Errorf("verify %s for usage %v: %v", name, usage, err)
			}
		}
	}
	for _, name := range []string{"ca", "node-1"} {
		if _, err := tls.LoadX509KeyPair(filepath.Join(dir, name+".crt"), filepath.Join(dir, name+".key")); err != nil {
			t.Errorf("%s: certificate and key do not match: %v", name, err)
		}
	}
}

func TestGenerateAllBackdatesAndLimitsValidity(t *testing.T) {
	dir := t.TempDir()
	if err := GenerateAll(dir, "node", nil); err != nil {
		t.Fatal(err)
	}
	for name, validity := range map[string]time.Duration{"ca": caValidityDuration, "node": nodeValidityDuration} {
		cert := readCertificate(t, filepath.Join(dir, name+".crt"))
		if drift := time.Until(cert.NotBefore) - certNotBeforeOffset; drift.Abs() > time.Minute {
			t.Errorf("%s: NotBefore is off by %v", name, drift)
		}
		if drift := time.Until(cert.NotAfter) - validity; drift.Abs() > time.Minute {
			t.Errorf("%s: NotAfter is off by %v", name, drift)
		}
	}
}

func TestGenerateAllKeepsFilesPrivate(t *testing.T) {
	dir := t.TempDir()
	if err := GenerateAll(dir, "node", nil); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"ca.crt", "ca.key", "node.crt", "node.key"} {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0600 {
			t.Errorf("%s: mode %v, want 0600", name, info.Mode().Perm())
		}
	}
}
