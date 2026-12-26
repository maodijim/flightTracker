package main

import (
	"bytes"
	"crypto/x509"
	"net"
	"testing"
	"time"
)

func TestCertificateFor(t *testing.T) {
	t.Setenv("TLS_DIR", t.TempDir())
	for addr, want := range map[string][]string{"127.0.0.1:8080": {"127.0.0.1"}, "192.168.1.12:8080": {"127.0.0.1", "192.168.1.12"}} {
		pair, err := certificateFor(addr)
		if err != nil {
			t.Fatal(err)
		}
		leaf, err := x509.ParseCertificate(pair.Certificate[0])
		if err != nil {
			t.Fatal(err)
		}
		again, err := certificateFor(addr)
		if err != nil || !bytes.Equal(pair.Certificate[0], again.Certificate[0]) {
			t.Fatalf("certificate not reused: %v", err)
		}
		if reusableCertificate(leaf, []net.IP(leaf.IPAddresses), leaf.NotAfter.Add(-30*24*time.Hour)) {
			t.Fatal("expected renewal")
		}
		if len(leaf.IPAddresses) != len(want) {
			t.Fatalf("%s: got %v", addr, leaf.IPAddresses)
		}
		for _, ip := range want {
			if err := leaf.VerifyHostname(ip); err != nil {
				t.Fatal(err)
			}
		}
	}
}
