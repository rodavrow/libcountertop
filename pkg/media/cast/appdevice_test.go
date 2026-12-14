package cast

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

type fakeForecast struct {
	key    *rsa.PrivateKey
	device []byte
	ica    []byte
	hashes []string
	asked  []string
}

func (f *fakeForecast) chain() [][]byte { return [][]byte{f.device, f.ica} }

func newFakeForecast(t *testing.T) (*fakeForecast, *httptest.Server) {
	t.Helper()
	caKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Test Cast ICA"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	ica, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "00000000000000000000 02:00:00:00:00:01"},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(time.Hour),
	}
	device, err := x509.CreateCertificate(rand.Reader, tmpl, caTmpl, &key.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeForecast{key: key, device: device, ica: ica}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/cert", func(w http.ResponseWriter, r *http.Request) {
		f.asked = append(f.asked, "cert:"+r.URL.Query().Get("id"))
		var chain []byte
		for _, der := range f.chain() {
			chain = append(
				chain,
				pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})...)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"chain_pem": string(chain)})
	})
	mux.HandleFunc("POST /api/sign", func(w http.ResponseWriter, r *http.Request) {
		var ask struct {
			Input    string `json:"input"`
			Digest   string `json:"digest"`
			Hash     string `json:"hash"`
			Identity string `json:"identity"`
		}
		if err := json.NewDecoder(r.Body).Decode(&ask); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f.hashes = append(f.hashes, ask.Hash)
		f.asked = append(f.asked, "sign:"+ask.Identity)
		h, digest := crypto.SHA256, sha256.Sum256([]byte(ask.Input))
		sum := digest[:]
		if ask.Hash == "sha1" {
			d := sha1.Sum([]byte(ask.Input))
			h, sum = crypto.SHA1, d[:]
		}
		if ask.Digest != "" {
			var err error
			if sum, err = hex.DecodeString(ask.Digest); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
		}
		sig, err := rsa.SignPKCS1v15(rand.Reader, f.key, h, sum)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{
			"signature": base64.RawURLEncoding.EncodeToString(sig),
		})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return f, srv
}

func TestTheAppDeviceIDIsSignedWithSHA1ByTheDeviceKey(t *testing.T) {
	f, srv := newFakeForecast(t)
	chain, err := Forecast{URL: srv.URL}.Chain(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(chain) != 2 {
		t.Fatalf("chain of %d", len(chain))
	}
	d, err := Forecast{URL: srv.URL}.AppDevice(
		context.Background(),
		chain,
		"0123456789ABCDEF0123456789ABCDEF",
	)
	if err != nil {
		t.Fatal(err)
	}
	if d.ID != "0123456789ABCDEF0123456789ABCDEF" {
		t.Errorf("id %q", d.ID)
	}
	block, _ := pem.Decode([]byte(d.Certificate))
	if block == nil || string(block.Bytes) != string(f.device) {
		t.Error("the certificate is not the device certificate")
	}
	if len(f.hashes) != 1 || f.hashes[0] != "sha1" {
		t.Errorf("forecast asked for %v", f.hashes)
	}
	sig, err := base64.StdEncoding.DecodeString(d.SignedData)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha1.Sum([]byte(d.ID))
	if err := rsa.VerifyPKCS1v15(&f.key.PublicKey, crypto.SHA1, sum[:], sig); err != nil {
		t.Errorf("signature: %v", err)
	}
}

func TestTheChosenIdentityIsAskedForOnEveryCall(t *testing.T) {
	f, srv := newFakeForecast(t)
	for _, id := range []string{"02:00:00:00:00:02", ""} {
		f.asked = nil
		fc := Forecast{URL: srv.URL, Identity: id}
		chain, err := fc.Chain(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fc.AppDevice(context.Background(), chain, "x"); err != nil {
			t.Fatal(err)
		}
		want := []string{"cert:" + id, "sign:" + id}
		if !slices.Equal(f.asked, want) {
			t.Errorf("identity %q: forecast was asked %v, want %v", id, f.asked, want)
		}
	}
}

func TestTheHotspotBSSIDIsTheMACInTheDeviceName(t *testing.T) {
	f, _ := newFakeForecast(t)
	if got := HotspotBSSID(f.device); got != "02:00:00:00:00:01" {
		t.Errorf("colon form gave %q", got)
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(3),
		Subject:      pkix.Name{CommonName: "AAAAAA 020000000003"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	if got := HotspotBSSID(der); got != "02:00:00:00:00:03" {
		t.Errorf("bare form gave %q", got)
	}
}

func TestTheEurekaSignCoversTheDeviceFieldsWithBothHashes(t *testing.T) {
	f, srv := newFakeForecast(t)
	e := NewEureka(kitchen, "Panel", "0.0.1")
	e.DeviceInfo.PublicKey = "PUBLIC"
	e.DeviceInfo.HotspotBSSID = HotspotBSSID(f.device)
	s, err := Forecast{URL: srv.URL}.EurekaSign(context.Background(), f.chain(), e)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Nonce) != 16 {
		t.Errorf("nonce %q", s.Nonce)
	}
	block, _ := pem.Decode([]byte(s.Certificate))
	if block == nil || string(block.Bytes) != string(f.device) {
		t.Error("the certificate is not the device certificate")
	}
	if len(s.IntermediateCerts) != 1 {
		t.Fatalf("%d intermediates", len(s.IntermediateCerts))
	}
	block, _ = pem.Decode([]byte(s.IntermediateCerts[0]))
	if block == nil || string(block.Bytes) != string(f.ica) {
		t.Error("the intermediate is not the forecast intermediate")
	}
	text := []byte(strings.Join([]string{
		"Kitchen", kitchen.UDN(), "02:00:00:00:00:01", "PUBLIC", s.Nonce,
	}, ","))
	sig1, _ := base64.StdEncoding.DecodeString(s.SignedData)
	sum1 := sha1.Sum(text)
	if err := rsa.VerifyPKCS1v15(&f.key.PublicKey, crypto.SHA1, sum1[:], sig1); err != nil {
		t.Errorf("signed_data: %v", err)
	}
	sig2, _ := base64.StdEncoding.DecodeString(s.SignedData2)
	sum2 := sha256.Sum256(text)
	if err := rsa.VerifyPKCS1v15(&f.key.PublicKey, crypto.SHA256, sum2[:], sig2); err != nil {
		t.Errorf("signed_data2: %v", err)
	}
}

func TestSignIsMadeOnlyWhenAskedForAndCarriesItsDeviceFields(t *testing.T) {
	e := NewEureka(kitchen, "Panel", "0.0.1")
	calls := 0
	sign := func(e *Eureka) error {
		calls++
		e.DeviceInfo.HotspotBSSID = "02:00:00:00:00:01"
		e.Sign = &Sign{Nonce: "0123456789abcdef"}
		return nil
	}
	if got := e.Answer([]string{"name", "device_info"}, sign); got["sign"] != nil || calls != 0 {
		t.Errorf("unasked sign: %v, %d calls", got["sign"], calls)
	}
	got := e.Answer([]string{"name", "device_info", "sign"}, sign)
	if calls != 1 {
		t.Errorf("%d calls", calls)
	}
	s, _ := got["sign"].(map[string]any)
	if s["nonce"] != "0123456789abcdef" {
		t.Errorf("sign %v", got["sign"])
	}
	info, _ := got["device_info"].(map[string]any)
	if info["hotspot_bssid"] != "02:00:00:00:00:01" {
		t.Errorf("device_info %v", info)
	}
	failed := e.Answer([]string{"sign"}, func(*Eureka) error { return ErrUnknownApp })
	if failed["sign"] != nil {
		t.Errorf("failed sign gave %v", failed)
	}
}

func TestGetAppDeviceIDIsAnsweredOnTheSetupChannel(t *testing.T) {
	r := NewReceiver("Kitchen")
	var asked string
	r.AppDevice = func(app string) (AppDevice, error) {
		asked = app
		return AppDevice{ID: "ABC", Certificate: "PEM", SignedData: "SIG"}, nil
	}
	envelope, data := answer(
		t,
		r,
		`{"type":"get_app_device_id","request_id":1026,"cast_local_authorization_token":"","data":{"app_id":"E8C28D3C"}}`,
	)
	if asked != HomeApp {
		t.Errorf("asked for %q", asked)
	}
	if envelope["type"] != TypeAppDeviceID || envelope["request_id"] != float64(1026) ||
		envelope["response_code"] != float64(200) {
		t.Errorf("envelope %v", envelope)
	}
	if data["app_device_id"] != "ABC" || data["certificate"] != "PEM" ||
		data["signed_data"] != "SIG" {
		t.Errorf("data %v", data)
	}
}

func TestOfferIsAnsweredNotFound(t *testing.T) {
	envelope, _ := answer(
		t,
		NewReceiver("Kitchen"),
		`{"type":"offer","request_id":1209,"cast_local_authorization_token":""}`,
	)
	want := map[string]any{
		"type":            "offer",
		"request_id":      float64(1209),
		"response_code":   float64(404),
		"response_string": "Not Found",
	}
	if len(envelope) != len(want) {
		t.Errorf("envelope %v", envelope)
	}
	for k, v := range want {
		if envelope[k] != v {
			t.Errorf("%s = %v, want %v", k, envelope[k], v)
		}
	}
}

func TestTheHomeAppsGroupsAreAnsweredLikeAStockDevice(t *testing.T) {
	e := NewEureka(kitchen, "Panel", "0.0.1")
	e.Place("10.0.0.5", "America/New_York", 12.5)
	got := e.Answer([]string{"name", "device_info", "net", "setup", "settings"}, nil)
	setup, _ := got["setup"].(map[string]any)
	if setup["setup_state"] != float64(SetupDone) || setup["tos_accepted"] != true {
		t.Errorf("setup %v", setup)
	}
	if _, ok := setup["stats"].(map[string]any); !ok {
		t.Errorf("setup stats %v", setup)
	}
	net, _ := got["net"].(map[string]any)
	if net["ip_address"] != "10.0.0.5" || net["online"] != true {
		t.Errorf("net %v", net)
	}
	settings, _ := got["settings"].(map[string]any)
	if settings["timezone"] != "America/New_York" || settings["locale"] != "en-US" {
		t.Errorf("settings %v", settings)
	}
	info, _ := got["device_info"].(map[string]any)
	if info["environment"] != "home" || info["uptime"] != 12.5 {
		t.Errorf("device_info %v", info)
	}
	flat := e.Answer(nil, nil)
	for _, g := range []string{"net", "setup", "settings"} {
		if flat[g] != nil {
			t.Errorf("unasked group %s in %v", g, flat)
		}
	}
}

func TestAFailedAppDeviceIDIsUnanswered(t *testing.T) {
	r := NewReceiver("Kitchen")
	r.AppDevice = func(string) (AppDevice, error) { return AppDevice{}, ErrUnknownApp }
	out, err := r.Receive(from(SenderID, NSSetup,
		`{"type":"get_app_device_id","request_id":1,"data":{"app_id":"00000000"}}`))
	if err != nil || len(out) != 0 {
		t.Errorf("%d answers, %v", len(out), err)
	}
}
