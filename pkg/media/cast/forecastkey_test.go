package cast

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net"
	"testing"
	"time"
)

func serverIdentity(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(9),
		Subject:      pkix.Name{CommonName: "leader"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func TestAForecastIdentityPassesClientAuthentication(t *testing.T) {
	fake, srv := newFakeForecast(t)
	f := Forecast{URL: srv.URL}
	chain, err := f.Chain(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	cert, err := f.Certificate(chain)
	if err != nil {
		t.Fatal(err)
	}

	ica, err := x509.ParseCertificate(fake.ica)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(ica)

	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{serverIdentity(t)},
		ClientAuth:   tls.RequireAndVerifyClientCert,
		ClientCAs:    roots,
		MaxVersion:   tls.VersionTLS12,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	accepted := make(chan error, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			accepted <- err
			return
		}
		defer c.Close()
		accepted <- c.(*tls.Conn).Handshake()
	}()

	raw, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	conn := tls.Client(raw, &tls.Config{
		InsecureSkipVerify: true,
		MaxVersion:         tls.VersionTLS12,
		GetClientCertificate: func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
			return &cert, nil
		},
	})
	defer conn.Close()
	if err := conn.Handshake(); err != nil {
		t.Fatal(err)
	}
	if err := <-accepted; err != nil {
		t.Fatalf("server refused the forecast identity: %v", err)
	}
	if len(fake.hashes) == 0 || fake.hashes[len(fake.hashes)-1] != "sha256" {
		t.Errorf("signing requests %v", fake.hashes)
	}
}

func TestTheForecastKeyRefusesPSS(t *testing.T) {
	_, srv := newFakeForecast(t)
	f := Forecast{URL: srv.URL}
	chain, _ := f.Chain(context.Background())
	cert, err := f.Certificate(chain)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("x"))
	_, err = cert.PrivateKey.(crypto.Signer).Sign(nil, sum[:], &rsa.PSSOptions{Hash: crypto.SHA256})
	if !errors.Is(err, ErrForecastPSS) {
		t.Errorf("err %v", err)
	}
}
