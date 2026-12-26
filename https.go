package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

func serveHTTPS(s *http.Server) error {
	cert, key := os.Getenv("TLS_CERT_FILE"), os.Getenv("TLS_KEY_FILE")
	if (cert == "") != (key == "") {
		return errors.New("set TLS_CERT_FILE and TLS_KEY_FILE together")
	}
	if cert == "" {
		pair, err := certificateFor(s.Addr)
		if err != nil {
			return err
		}
		s.TLSConfig = &tls.Config{Certificates: []tls.Certificate{pair}}
	}
	log.Print("FlightTracker: https://", s.Addr)
	return s.ListenAndServeTLS(cert, key)
}

func certificateFor(addr string) (tls.Certificate, error) {
	bind, err := net.ResolveTCPAddr("tcp", addr)
	if err != nil {
		return tls.Certificate{}, err
	}
	ips := []net.IP{net.IPv4(127, 0, 0, 1)}
	if bind.IP.IsUnspecified() || bind.IP == nil {
		addrs, err := net.InterfaceAddrs()
		if err != nil {
			return tls.Certificate{}, err
		}
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsGlobalUnicast() {
				ips = append(ips, n.IP)
			}
		}
	} else if !bind.IP.Equal(ips[0]) {
		ips = append(ips, bind.IP)
	}
	dir := os.Getenv("TLS_DIR")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return tls.Certificate{}, err
		}
		dir = filepath.Join(home, ".config", "flighttracker", "tls")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return tls.Certificate{}, err
	}
	path := filepath.Join(dir, "self-signed.pem")
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return tls.Certificate{}, err
	}
	if pair, err := tls.X509KeyPair(data, data); err == nil && reusableCertificate(pair.Leaf, ips, time.Now()) {
		return pair, nil
	}
	log.Print("Generating self-signed HTTPS certificate for ", ips)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	now := time.Now()
	template := &x509.Certificate{IPAddresses: ips, NotBefore: now.Add(-5 * time.Minute), NotAfter: now.AddDate(1, 0, 0), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	priv, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return tls.Certificate{}, err
	}
	data = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	data = append(data, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: priv})...)
	f, err := os.CreateTemp(dir, ".tls-*")
	if err != nil {
		return tls.Certificate{}, err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return tls.Certificate{}, err
	}
	if closeErr != nil {
		return tls.Certificate{}, closeErr
	}
	if err = os.Rename(f.Name(), path); err != nil {
		return tls.Certificate{}, err
	}
	return tls.X509KeyPair(data, data)
}

func reusableCertificate(c *x509.Certificate, ips []net.IP, now time.Time) bool {
	if c == nil || now.Before(c.NotBefore) || !c.NotAfter.After(now.Add(30*24*time.Hour)) || len(c.IPAddresses) != len(ips) || c.CheckSignature(c.SignatureAlgorithm, c.RawTBSCertificate, c.Signature) != nil {
		return false
	}
	for _, ip := range ips {
		if c.VerifyHostname(ip.String()) != nil {
			return false
		}
	}
	return true
}

func probeState(addr string, secure bool) (*http.Response, error) {
	bind, err := net.ResolveTCPAddr("tcp", addr)
	if err != nil {
		return nil, err
	}
	if bind.IP == nil || bind.IP.IsUnspecified() {
		bind.IP = net.IPv4(127, 0, 0, 1)
	}
	client := http.Client{Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	scheme := "http"
	if secure {
		scheme = "https"
		// Local readiness only: the server may use a self-signed certificate.
		client.Transport = &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}
	}
	return client.Get(scheme + "://" + bind.String() + "/api/state")
}
