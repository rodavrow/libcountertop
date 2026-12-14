// Package ccs registers the device with Google's Cloud Cast service so it shows
// online in the Google Home app, and holds the GCM channel that carries cloud
// status pings.
package ccs

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"strings"
	"time"

	"google.golang.org/protobuf/encoding/protowire"

	"github.com/ygelfand/libcountertop/pkg/media/cast"
)

const (
	registerURL = "https://clients3.google.com/cast/cloudcast/device/register?rt=b"
	cloudApp    = "38579375"
	claimTmpl   = `{"aud":"https://www.googleapis.com/oauth2/v3/token","groups.claims.jwt.cast.google.com":"1234:dogfood","scope":"https://www.google.com/accounts/OAuthLogin","iss":"${CAST-APP-DEVICE-ID}@cast-devices.gserviceaccount.com"}`
	statusURL   = "https://clients3.google.com/cast/cloudcast/report_device_status?rt=b"
	jwtLife     = time.Hour
	jwtWindow   = 30 * time.Minute
	reregister  = 360 * time.Minute
	retry       = 30 * time.Second
)

type linkState int32

const (
	linked               linkState = 1
	notLinked            linkState = 2
	linkedNetworkChanged linkState = 3
)

func (l linkState) String() string {
	switch l {
	case linked:
		return "linked"
	case notLinked:
		return "not linked"
	case linkedNetworkChanged:
		return "linked, network changed"
	}
	return fmt.Sprintf("unknown (%d)", int32(l))
}

type config struct {
	Heartbeat time.Duration
	Link      linkState
}

// Config is what castreceiver hands the cloud presence manager.
type Config struct {
	Keep     func(name string) cast.Kept
	Device   func() cast.Device
	Forecast func(ctx context.Context) (cast.Forecast, [][]byte, error)
	Build    string
	Client   *http.Client
	Volume   func() (level float64, muted bool)
	Link     func(state string)
}

// Manager keeps the device registered with CCS and online.
type Manager struct {
	cfg   Config
	gcm   *gcm
	again chan struct{}
}

func New(cfg Config) *Manager {
	return &Manager{
		cfg:   cfg,
		gcm:   newGCM(cfg.Keep("gcm"), cfg.Client),
		again: make(chan struct{}, 1),
	}
}

// Reregister makes Run register again now.
func (m *Manager) Reregister() {
	select {
	case m.again <- struct{}{}:
	default:
	}
}

// Run registers with CCS and re-registers on the cloud's interval until ctx is
// cancelled, holding the GCM channel for incoming pings.
func (m *Manager) Run(ctx context.Context) {
	token, err := m.gcm.ensure(ctx)
	if err != nil {
		slog.Warn("cloud presence: no gcm token", "err", err)
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	holding := false
	for {
		wait := jittered(reregister)
		c, err := m.register(ctx, token)
		switch {
		case err != nil:
			slog.Warn("cloud presence: register failed", "err", err)
			wait = retry
		default:
			if m.cfg.Link != nil {
				m.cfg.Link(c.Link.String())
			}
			m.gcm.heartbeat.Store(int64(c.Heartbeat))
			if !holding {
				holding = true
				go m.hold(ctx)
			}
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-m.again:
			t.Stop()
		case <-t.C:
		}
	}
}

func (m *Manager) hold(ctx context.Context) {
	for ctx.Err() == nil {
		err := m.gcm.listen(ctx, func(p push) {
			slog.Debug(
				"cloud presence: gcm push",
				"type",
				p.Type,
				"stanza",
				hex.EncodeToString(p.Raw),
			)
			switch p.Type {
			case "GET_STATUS":
				go m.answerStatus(ctx, p.ProtoData)
			case "HDS_MESSAGE":
				m.hds(p.Data)
			}
		})
		if ctx.Err() != nil {
			return
		}
		slog.Debug("cloud presence: gcm connection ended", "err", err)
		t := time.NewTimer(retry)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}

func (m *Manager) hds(data []byte) {
	h, ok := parseHDS(data)
	if !ok {
		slog.Debug("cloud presence: hds message unreadable", "data", hex.EncodeToString(data))
		return
	}
	slog.Info(
		"cloud presence: hds request",
		"type",
		h.Type,
		"request",
		h.RequestID,
		"reply",
		h.ReplyURL,
	)
	if h.Type == refreshConfig {
		m.Reregister()
	}
}

func (m *Manager) post(ctx context.Context, url string, body []byte) ([]byte, error) {
	dev := m.cfg.Device()
	f, chain, err := m.cfg.Forecast(ctx)
	if err != nil {
		return nil, fmt.Errorf("forecast: %w", err)
	}
	if len(chain) == 0 {
		return nil, fmt.Errorf("empty forecast chain")
	}
	issued := time.Now().Truncate(jwtWindow)
	expires := issued.Add(jwtLife)
	payload, err := withTimes(
		cast.RenderClaims(claimTmpl, "chromecast", dev.CloudID(), ""),
		issued.Unix(),
		expires.Unix(),
	)
	if err != nil {
		return nil, err
	}
	jwt, err := cast.CastJWT(ctx, payload, f.Signer(time.Until(expires)))
	if err != nil {
		return nil, fmt.Errorf("jwt: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	var inter []string
	for _, der := range chain[1:] {
		inter = append(inter, base64.StdEncoding.EncodeToString(der))
	}
	req.Header.Set("Content-Type", "application/x-protobuf")
	req.Header.Set("CAST-JWT", jwt)
	req.Header.Set("CAST-APP-ID", cloudApp)
	req.Header.Set("CAST-PROD", "chromecast")
	req.Header.Set("CAST-APP-DEVICE-ID", dev.CloudID())
	req.Header.Set("CAST-BUILD-NUMBER", m.cfg.Build)
	req.Header.Set("CAST-CERT", base64.StdEncoding.EncodeToString(chain[0]))
	req.Header.Set("CAST-CERT-CHAIN", strings.Join(inter, ";"))

	resp, err := m.cfg.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %q", resp.Status, out)
	}
	return out, nil
}

func (m *Manager) register(ctx context.Context, token string) (config, error) {
	dev := m.cfg.Device()
	out, err := m.post(ctx, registerURL, registerBody(dev.CloudID(), token, dev.Name))
	if err != nil {
		return config{}, fmt.Errorf("register: %w", err)
	}
	c, err := parseRegister(out)
	if err != nil {
		return config{}, fmt.Errorf("register reply: %w", err)
	}
	slog.Info(
		"cloud presence: registered",
		"cloud_id", dev.CloudID(),
		"link", c.Link,
		"heartbeat", c.Heartbeat,
	)
	return c, nil
}

func parseRegister(b []byte) (config, error) {
	msg, err := field(b, 1)
	if err != nil {
		return config{}, err
	}
	var c config
	for len(msg) > 0 {
		num, typ, n := protowire.ConsumeTag(msg)
		if n < 0 {
			return config{}, fmt.Errorf("bad tag")
		}
		msg = msg[n:]
		if typ == protowire.VarintType {
			v, m := protowire.ConsumeVarint(msg)
			if m < 0 {
				return config{}, fmt.Errorf("bad field %d", num)
			}
			msg = msg[m:]
			switch num {
			case 2:
				c.Heartbeat = time.Duration(int32(v)) * time.Millisecond
			case 3:
				c.Link = linkState(v)
			}
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, msg)
		if m < 0 {
			return config{}, fmt.Errorf("bad field %d", num)
		}
		msg = msg[m:]
	}
	return c, nil
}

func field(b []byte, want protowire.Number) ([]byte, error) {
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return nil, fmt.Errorf("bad tag")
		}
		b = b[n:]
		if num == want && typ == protowire.BytesType {
			v, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return nil, fmt.Errorf("bad field %d", num)
			}
			return v, nil
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			return nil, fmt.Errorf("bad field %d", num)
		}
		b = b[m:]
	}
	return nil, fmt.Errorf("no field %d", want)
}

func jittered(d time.Duration) time.Duration {
	return d*9/10 + time.Duration(rand.Int64N(int64(d/5)+1))
}

func registerBody(cloudID, token, name string) []byte {
	var dev []byte
	dev = protowire.AppendTag(dev, 1, protowire.BytesType)
	dev = protowire.AppendString(dev, cloudID)
	dev = protowire.AppendTag(dev, 2, protowire.BytesType)
	dev = protowire.AppendString(dev, token)
	dev = protowire.AppendTag(dev, 4, protowire.BytesType)
	dev = protowire.AppendString(dev, name)
	dev = protowire.AppendTag(dev, 11, protowire.BytesType)
	dev = protowire.AppendString(dev, cloudID)
	var req []byte
	req = protowire.AppendTag(req, 1, protowire.BytesType)
	return protowire.AppendBytes(req, dev)
}

func withTimes(payload string, iat, exp int64) (string, error) {
	var m map[string]any
	if err := json.Unmarshal([]byte(payload), &m); err != nil {
		return "", err
	}
	m["iat"] = iat
	m["exp"] = exp
	b, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
