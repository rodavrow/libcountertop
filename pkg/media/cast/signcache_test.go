package cast

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"testing"
	"time"
)

type memKept struct{ data []byte }

func (k *memKept) Load(v any) bool { return k.data != nil && json.Unmarshal(k.data, v) == nil }

func (k *memKept) Save(v any) error {
	b, err := json.Marshal(v)
	k.data = b
	return err
}

func (k *memKept) Clear() error {
	k.data = nil
	return nil
}

func TestUncachedSigningAlwaysAsksForecast(t *testing.T) {
	f, srv := newFakeForecast(t)
	fc := Forecast{URL: srv.URL, Cache: NewSignCache(&memKept{})}
	for range 2 {
		if _, err := fc.SignInput(context.Background(), "same"); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.hashes) != 2 {
		t.Errorf("forecast asked %d times, want 2", len(f.hashes))
	}
}

func TestAKeptSignatureIsReusedForTheSameInput(t *testing.T) {
	f, srv := newFakeForecast(t)
	sign := Forecast{URL: srv.URL, Cache: NewSignCache(&memKept{})}.Signer(time.Hour)
	first, err := sign(context.Background(), "same")
	if err != nil {
		t.Fatal(err)
	}
	again, err := sign(context.Background(), "same")
	if err != nil || again != first {
		t.Fatalf("again %q, %v", again, err)
	}
	if _, err := sign(context.Background(), "other"); err != nil {
		t.Fatal(err)
	}
	if len(f.hashes) != 2 {
		t.Errorf("forecast asked %d times, want 2", len(f.hashes))
	}
}

func TestAnExpiredSignatureIsNotReturned(t *testing.T) {
	c := NewSignCache(&memKept{})
	now := time.Now()
	c.put("k", "sig", now.Add(-2*time.Hour), time.Hour)
	if _, ok := c.get("k", now); ok {
		t.Error("an expired signature came back")
	}
	c.put("forever", "sig", now.Add(-24*time.Hour), Forever)
	if got, ok := c.get("forever", now); !ok || got != "sig" {
		t.Errorf("forever gave %q, %v", got, ok)
	}
}

func TestSignaturesSurviveARestart(t *testing.T) {
	f, srv := newFakeForecast(t)
	kept := &memKept{}
	first, err := Forecast{
		URL:   srv.URL,
		Cache: NewSignCache(kept),
	}.AppDevice(
		context.Background(),
		f.chain(),
		"id",
	)
	if err != nil {
		t.Fatal(err)
	}
	again, err := Forecast{
		URL:   srv.URL,
		Cache: NewSignCache(kept),
	}.AppDevice(
		context.Background(),
		f.chain(),
		"id",
	)
	if err != nil || again.SignedData != first.SignedData {
		t.Fatalf("again %+v, %v", again, err)
	}
	if len(f.hashes) != 1 {
		t.Errorf("forecast asked %d times, want 1", len(f.hashes))
	}
}

func TestTheEurekaSignRepeatsForTheSameDevice(t *testing.T) {
	f, srv := newFakeForecast(t)
	fc := Forecast{URL: srv.URL, Cache: NewSignCache(&memKept{})}
	var e Eureka
	e.Name = "Den"
	first, err := fc.EurekaSign(context.Background(), f.chain(), e)
	if err != nil {
		t.Fatal(err)
	}
	again, err := fc.EurekaSign(context.Background(), f.chain(), e)
	if err != nil {
		t.Fatal(err)
	}
	if again.Nonce != first.Nonce || again.SignedData != first.SignedData ||
		again.SignedData2 != first.SignedData2 || len(first.Nonce) != 16 {
		t.Errorf("first %+v, again %+v", first, again)
	}
	if len(f.hashes) != 2 {
		t.Errorf("forecast asked %d times, want 2", len(f.hashes))
	}
}

func TestTheTLSKeyAlwaysAsksForecast(t *testing.T) {
	f, srv := newFakeForecast(t)
	cert, err := Forecast{URL: srv.URL, Cache: NewSignCache(&memKept{})}.Certificate(f.chain())
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte("handshake"))
	signer := cert.PrivateKey.(crypto.Signer)
	for range 2 {
		if _, err := signer.Sign(rand.Reader, digest[:], crypto.SHA256); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.hashes) != 2 {
		t.Errorf("forecast asked %d times, want 2", len(f.hashes))
	}
}
