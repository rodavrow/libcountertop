package cast

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const forecastMost = 1 << 20

type ForecastRequest struct {
	Public   string   `json:"public"`
	Nonce    string   `json:"nonce,omitempty"`
	Hashes   []string `json:"hashes"`
	Identity string   `json:"identity,omitempty"`
}

type ForecastReply struct {
	Device        string   `json:"device"`
	Intermediate  string   `json:"intermediate,omitempty"`
	Intermediates []string `json:"intermediates,omitempty"`
	Public        string   `json:"public"`
	SHA1          string   `json:"sha1,omitempty"`
	SHA256        string   `json:"sha256,omitempty"`
	NotBefore     int64    `json:"notBefore"`
	NotAfter      int64    `json:"notAfter"`
	Now           int64    `json:"now"`
}

func (h Hash) cryptoHash() crypto.Hash {
	if h == SHA256 {
		return crypto.SHA256
	}
	return crypto.SHA1
}

func forecastDigest(h Hash, nonce, peer []byte) []byte {
	sum := h.cryptoHash().New()
	sum.Write(nonce)
	sum.Write(peer)
	return sum.Sum(nil)
}

func SignForecast(key *rsa.PrivateKey, h Hash, nonce, peer []byte) ([]byte, error) {
	return rsa.SignPKCS1v15(rand.Reader, key, h.cryptoHash(), forecastDigest(h, nonce, peer))
}

func VerifyForecast(deviceDER, nonce, peer, signature []byte, h Hash) error {
	cert, err := x509.ParseCertificate(deviceDER)
	if err != nil {
		return fmt.Errorf("cast: forecast device certificate: %w", err)
	}
	pub, ok := cert.PublicKey.(*rsa.PublicKey)
	if !ok {
		return errors.New("cast: forecast device certificate is not RSA")
	}
	return rsa.VerifyPKCS1v15(pub, h.cryptoHash(), forecastDigest(h, nonce, peer), signature)
}

func ForecastBody(identity string, public, nonce []byte, hashes []Hash) ([]byte, error) {
	names := make([]string, len(hashes))
	for i, h := range hashes {
		names[i] = h.String()
	}
	req := ForecastRequest{
		Public:   base64.StdEncoding.EncodeToString(public),
		Hashes:   names,
		Identity: identity,
	}
	if len(nonce) > 0 {
		req.Nonce = base64.StdEncoding.EncodeToString(nonce)
	}
	return json.Marshal(req)
}

func ParseForecast(body []byte, key crypto.PrivateKey) (*Credentials, time.Time, error) {
	var r ForecastReply
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, time.Time{}, fmt.Errorf("cast: the forecast answer: %w", err)
	}

	public, err := base64.StdEncoding.DecodeString(r.Public)
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("cast: the forecast public: %w", err)
	}
	leaf, err := x509.ParseCertificate(public)
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("cast: the forecast public certificate: %w", err)
	}
	device, err := base64.StdEncoding.DecodeString(r.Device)
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("cast: the forecast device: %w", err)
	}
	if _, err := x509.ParseCertificate(device); err != nil {
		return nil, time.Time{}, fmt.Errorf("cast: the forecast device certificate: %w", err)
	}

	encoded := r.Intermediates
	if len(encoded) == 0 && r.Intermediate != "" {
		encoded = []string{r.Intermediate}
	}
	intermediates := make([][]byte, 0, len(encoded))
	for i, enc := range encoded {
		der, err := base64.StdEncoding.DecodeString(enc)
		if err != nil {
			return nil, time.Time{}, fmt.Errorf("cast: the forecast intermediate %d: %w", i, err)
		}
		if _, err := x509.ParseCertificate(der); err != nil {
			return nil, time.Time{}, fmt.Errorf(
				"cast: the forecast intermediate %d certificate: %w",
				i,
				err,
			)
		}
		intermediates = append(intermediates, der)
	}

	var sha1, sha256 []byte
	if r.SHA1 != "" {
		if sha1, err = base64.StdEncoding.DecodeString(r.SHA1); err != nil {
			return nil, time.Time{}, fmt.Errorf("cast: the forecast sha1: %w", err)
		}
	}
	if r.SHA256 != "" {
		if sha256, err = base64.StdEncoding.DecodeString(r.SHA256); err != nil {
			return nil, time.Time{}, fmt.Errorf("cast: the forecast sha256: %w", err)
		}
	}

	return &Credentials{
		Peer:          tls.Certificate{Certificate: [][]byte{public}, PrivateKey: key, Leaf: leaf},
		Device:        device,
		Intermediates: intermediates,
		SHA1:          sha1,
		SHA256:        sha256,
		NotBefore:     time.Unix(r.NotBefore, 0),
		NotAfter:      time.Unix(r.NotAfter, 0),
		Remote:        true,
	}, time.Unix(r.Now, 0), nil
}

type Forecast struct {
	URL      string
	Identity string
	Client   *http.Client
	Cache    *SignCache
}

func (f Forecast) Sign(
	ctx context.Context,
	public, nonce []byte,
	hashes []Hash,
	key crypto.PrivateKey,
) (*Credentials, time.Time, error) {
	reqBody, err := ForecastBody(f.Identity, public, nonce, hashes)
	if err != nil {
		return nil, time.Time{}, err
	}
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		f.at("/api/attest"),
		bytes.NewReader(reqBody),
	)
	if err != nil {
		return nil, time.Time{}, err
	}
	req.Header.Set("Content-Type", "application/json")

	client := f.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("cast: forecast: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, time.Time{}, fmt.Errorf("cast: forecast %s: %s", f.URL, resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, forecastMost))
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("cast: forecast: %w", err)
	}
	return ParseForecast(body, key)
}

func (f Forecast) at(path string) string { return strings.TrimRight(f.URL, "/") + path }

func (f Forecast) SignInput(ctx context.Context, input string) (string, error) {
	return f.sign(ctx, map[string]string{"input": input}, 0)
}

// Signer signs inputs through the cache, keeping each signature for keep.
func (f Forecast) Signer(keep time.Duration) Signer {
	return func(ctx context.Context, input string) (string, error) {
		return f.sign(ctx, map[string]string{"input": input}, keep)
	}
}

// Stock devices sign the app-device id with the device key, RSA PKCS#1 v1.5 over SHA-1.
func (f Forecast) AppDevice(ctx context.Context, chain [][]byte, id string) (AppDevice, error) {
	sig, err := f.signed(ctx, SHA1, id, Forever)
	if err != nil {
		return AppDevice{}, err
	}
	return AppDevice{ID: id, Certificate: certPEM(chain[0]), SignedData: sig}, nil
}

func (f Forecast) EurekaSign(ctx context.Context, chain [][]byte, e Eureka) (*Sign, error) {
	nonce := eurekaNonce(chain[0])
	text := e.SignedText(nonce)
	sha1, err := f.signed(ctx, SHA1, text, Forever)
	if err != nil {
		return nil, err
	}
	sha256, err := f.signed(ctx, SHA256, text, Forever)
	if err != nil {
		return nil, err
	}
	intermediates := make([]string, 0, len(chain)-1)
	for _, der := range chain[1:] {
		intermediates = append(intermediates, certPEM(der))
	}
	return &Sign{
		Certificate:       certPEM(chain[0]),
		IntermediateCerts: intermediates,
		Nonce:             nonce,
		SignedData:        sha1,
		SignedData2:       sha256,
	}, nil
}

func eurekaNonce(device []byte) string {
	sum := sha256.Sum256(device)
	return base64.StdEncoding.EncodeToString(sum[:12])
}

func (f Forecast) signed(
	ctx context.Context,
	h Hash,
	input string,
	keep time.Duration,
) (string, error) {
	sig, err := f.sign(ctx, map[string]string{"input": input, "hash": h.String()}, keep)
	if err != nil {
		return "", err
	}
	raw, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil {
		return "", fmt.Errorf("cast: forecast sign: %w", err)
	}
	return base64.StdEncoding.EncodeToString(raw), nil
}

const forecastSignWait = 10 * time.Second

var ErrForecastPSS = errors.New("cast: forecast signs PKCS#1 v1.5 only")

type forecastKey struct {
	f   Forecast
	pub crypto.PublicKey
}

func (k forecastKey) Public() crypto.PublicKey { return k.pub }

func (k forecastKey) Sign(_ io.Reader, digest []byte, opts crypto.SignerOpts) ([]byte, error) {
	if _, pss := opts.(*rsa.PSSOptions); pss {
		return nil, ErrForecastPSS
	}
	var h Hash
	switch opts.HashFunc() {
	case crypto.SHA256:
		h = SHA256
	case crypto.SHA1:
		h = SHA1
	default:
		return nil, fmt.Errorf("cast: forecast cannot sign a %v digest", opts.HashFunc())
	}
	ctx, cancel := context.WithTimeout(context.Background(), forecastSignWait)
	defer cancel()
	sig, err := k.f.sign(
		ctx,
		map[string]string{"digest": hex.EncodeToString(digest), "hash": h.String()},
		0,
	)
	if err != nil {
		return nil, err
	}
	raw, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil {
		return nil, fmt.Errorf("cast: forecast sign: %w", err)
	}
	return raw, nil
}

func (f Forecast) Certificate(chain [][]byte) (tls.Certificate, error) {
	if len(chain) == 0 {
		return tls.Certificate{}, errors.New("cast: forecast chain has no certificates")
	}
	leaf, err := x509.ParseCertificate(chain[0])
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("cast: forecast certificate: %w", err)
	}
	return tls.Certificate{
		Certificate:                  chain,
		Leaf:                         leaf,
		PrivateKey:                   forecastKey{f: f, pub: leaf.PublicKey},
		SupportedSignatureAlgorithms: []tls.SignatureScheme{tls.PKCS1WithSHA256, tls.PKCS1WithSHA1},
	}, nil
}

func certPEM(der []byte) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func HotspotBSSID(device []byte) string {
	c, err := x509.ParseCertificate(device)
	if err != nil {
		return ""
	}
	fields := strings.Fields(c.Subject.CommonName)
	if len(fields) == 0 {
		return ""
	}
	mac := strings.ToUpper(strings.ReplaceAll(fields[len(fields)-1], ":", ""))
	if _, err := hex.DecodeString(mac); err != nil || len(mac) != 12 {
		return ""
	}
	pairs := make([]string, 0, 6)
	for i := 0; i < 12; i += 2 {
		pairs = append(pairs, mac[i:i+2])
	}
	return strings.Join(pairs, ":")
}

func (f Forecast) Chain(ctx context.Context) ([][]byte, error) {
	path := "/api/cert"
	if f.Identity != "" {
		path += "?id=" + url.QueryEscape(f.Identity)
	}
	body, err := f.get(ctx, path)
	if err != nil {
		return nil, fmt.Errorf("cast: forecast chain: %w", err)
	}
	var out struct {
		Chain string `json:"chain_pem"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("cast: forecast chain: %w", err)
	}
	var chain [][]byte
	rest := []byte(out.Chain)
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		if block.Type != "CERTIFICATE" {
			continue
		}
		if _, err := x509.ParseCertificate(block.Bytes); err != nil {
			return nil, fmt.Errorf("cast: forecast chain certificate %d: %w", len(chain), err)
		}
		chain = append(chain, block.Bytes)
	}
	if len(chain) == 0 {
		return nil, errors.New("cast: forecast chain has no certificates")
	}
	return chain, nil
}

func (f Forecast) client() *http.Client {
	if f.Client == nil {
		return http.DefaultClient
	}
	return f.Client
}

func (f Forecast) get(ctx context.Context, path string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.at(path), nil)
	if err != nil {
		return nil, err
	}
	resp, err := f.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", f.at(path), resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, forecastMost))
}

func (f Forecast) sign(
	ctx context.Context,
	ask map[string]string,
	keep time.Duration,
) (string, error) {
	if f.Identity != "" {
		ask["identity"] = f.Identity
	}
	if keep == 0 || f.Cache == nil {
		return f.fetchSignature(ctx, ask)
	}
	key := signKey(f.URL, ask)
	if sig, ok := f.Cache.get(key, time.Now()); ok {
		return sig, nil
	}
	sig, err := f.fetchSignature(ctx, ask)
	if err != nil {
		return "", err
	}
	f.Cache.put(key, sig, time.Now(), keep)
	return sig, nil
}

func (f Forecast) fetchSignature(ctx context.Context, ask map[string]string) (string, error) {
	reqBody, err := json.Marshal(ask)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		f.at("/api/sign"),
		bytes.NewReader(reqBody),
	)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := f.client().Do(req)
	if err != nil {
		return "", fmt.Errorf("cast: forecast sign: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, forecastMost))
	if err != nil {
		return "", fmt.Errorf("cast: forecast sign: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(body, &e)
		if e.Error != "" {
			return "", fmt.Errorf("cast: forecast sign: %s", e.Error)
		}
		return "", fmt.Errorf("cast: forecast sign: %s", resp.Status)
	}
	var out struct {
		Signature string `json:"signature"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", fmt.Errorf("cast: forecast sign: %w", err)
	}
	if out.Signature == "" {
		return "", errors.New("cast: forecast sign returned no signature")
	}
	return out.Signature, nil
}
