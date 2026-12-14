package ccs

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/protobuf/encoding/protowire"

	"github.com/ygelfand/libcountertop/pkg/media/cast"
)

const (
	gcmCheckinURL  = "https://android.clients.google.com/checkin"
	gcmRegisterURL = "https://android.clients.google.com/c2dm/register3"
	gcmMCSAddr     = "mtalk.google.com:5228"
	gcmChromeVer   = "136.0.7103.0"
	gcmApp         = "com.google.cast.cloud"
	gcmSender      = "1061202628697"
)

// GCMCreds is the persisted Google Cloud Messaging identity.
type GCMCreds struct {
	AndroidID     uint64   `json:"android_id"`
	SecurityToken uint64   `json:"security_token"`
	InstanceID    string   `json:"instance_id"`
	Token         string   `json:"token"`
	Received      []string `json:"received_persistent_ids,omitempty"`
}

// gcm is the device's GCM/MCS client: it owns the persisted identity, registers
// the cast cloud app, and holds the MCS connection that carries CCS pushes.
type gcm struct {
	keep      cast.Kept
	client    *http.Client
	creds     GCMCreds
	heartbeat atomic.Int64
}

func newGCM(keep cast.Kept, client *http.Client) *gcm {
	g := &gcm{keep: keep, client: client}
	keep.Load(&g.creds)
	return g
}

// ensure runs check-in and registration as needed and returns the GCM token.
func (g *gcm) ensure(ctx context.Context) (string, error) {
	if g.creds.AndroidID == 0 || g.creds.SecurityToken == 0 {
		if err := g.checkin(ctx); err != nil {
			return "", err
		}
	}
	if g.creds.Token == "" {
		if err := g.register(ctx); err != nil {
			return "", err
		}
	}
	return g.creds.Token, nil
}

func (g *gcm) checkin(ctx context.Context) error {
	var build []byte
	build = protowire.AppendTag(build, 1, protowire.VarintType)
	build = protowire.AppendVarint(build, 3)
	build = protowire.AppendTag(build, 2, protowire.BytesType)
	build = protowire.AppendString(build, gcmChromeVer)
	build = protowire.AppendTag(build, 3, protowire.VarintType)
	build = protowire.AppendVarint(build, 1)
	var checkin []byte
	checkin = protowire.AppendTag(checkin, 12, protowire.VarintType)
	checkin = protowire.AppendVarint(checkin, 3)
	checkin = protowire.AppendTag(checkin, 13, protowire.BytesType)
	checkin = protowire.AppendBytes(checkin, build)
	var req []byte
	req = protowire.AppendTag(req, 2, protowire.VarintType)
	req = protowire.AppendVarint(req, 0)
	req = protowire.AppendTag(req, 4, protowire.BytesType)
	req = protowire.AppendBytes(req, checkin)
	req = protowire.AppendTag(req, 13, protowire.Fixed64Type)
	req = protowire.AppendFixed64(req, 0)
	req = protowire.AppendTag(req, 14, protowire.VarintType)
	req = protowire.AppendVarint(req, 3)
	req = protowire.AppendTag(req, 22, protowire.VarintType)
	req = protowire.AppendVarint(req, 0)

	hreq, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		gcmCheckinURL,
		bytes.NewReader(req),
	)
	if err != nil {
		return err
	}
	hreq.Header.Set("Content-Type", "application/x-protobuf")
	resp, err := g.client.Do(hreq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("gcm checkin %s: %q", resp.Status, body)
	}
	var id, tok uint64
	for b := body; len(b) > 0; {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return fmt.Errorf("gcm checkin: bad tag")
		}
		b = b[n:]
		if typ == protowire.Fixed64Type {
			v, m := protowire.ConsumeFixed64(b)
			switch num {
			case 7:
				id = v
			case 8:
				tok = v
			}
			b = b[m:]
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			return fmt.Errorf("gcm checkin: bad field %d", num)
		}
		b = b[m:]
	}
	if id == 0 || tok == 0 {
		return fmt.Errorf("gcm checkin: no android id or token")
	}
	g.creds.AndroidID, g.creds.SecurityToken = id, tok
	return g.keep.Save(&g.creds)
}

func instanceID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	b[0] = 0x70 | (b[0] & 0x0f)
	return base64.RawURLEncoding.EncodeToString(b)
}

func (g *gcm) register(ctx context.Context) error {
	if g.creds.InstanceID == "" {
		g.creds.InstanceID = instanceID()
	}
	form := url.Values{
		"app":       {"org.chromium.Chromium"},
		"X-subtype": {gcmApp},
		"device":    {strconv.FormatUint(g.creds.AndroidID, 10)},
		"scope":     {"GCM"},
		"X-scope":   {"GCM"},
		"gmsv":      {strings.Split(gcmChromeVer, ".")[0]},
		"appid":     {g.creds.InstanceID},
		"sender":    {gcmSender},
	}
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		gcmRegisterURL,
		strings.NewReader(form.Encode()),
	)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set(
		"Authorization",
		fmt.Sprintf("AidLogin %d:%d", g.creds.AndroidID, g.creds.SecurityToken),
	)
	resp, err := g.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	tok, ok := strings.CutPrefix(strings.TrimSpace(string(body)), "token=")
	if !ok {
		return fmt.Errorf("gcm register %s: %q", resp.Status, body)
	}
	g.creds.Token = tok
	return g.keep.Save(&g.creds)
}

// push is one CCS message delivered over MCS: a type and its base64 proto_data.
type push struct {
	Type      string
	ProtoData []byte
	Data      []byte
	Raw       []byte
}

// listen holds the MCS connection and calls onPush for each incoming CCS
// message until ctx is cancelled or the connection drops.
func (g *gcm) listen(ctx context.Context, onPush func(push)) error {
	d := tls.Dialer{Config: &tls.Config{ServerName: "mtalk.google.com"}}
	conn, err := d.DialContext(ctx, "tcp", gcmMCSAddr)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.Write(append([]byte{41}, g.login(g.creds.Received)...)); err != nil {
		return err
	}
	stream := &mcsStream{out: 1, acked: map[int][]string{}}
	if len(g.creds.Received) > 0 {
		stream.acked[1] = slices.Clone(g.creds.Received)
	}
	r := bufio.NewReader(conn)
	if _, err := r.ReadByte(); err != nil { // version
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var mu sync.Mutex
	send := func(tag byte, build func(last int) []byte) error {
		mu.Lock()
		defer mu.Unlock()
		_, err := conn.Write(mcsFrame(tag, build(stream.send())))
		return err
	}
	go func() {
		<-ctx.Done()
		conn.Close()
	}()
	go g.ping(ctx, send)
	for {
		tag, msg, err := readMCS(r)
		if err != nil {
			return err
		}
		mu.Lock()
		confirmed := stream.receive(lastStreamID(tag, msg), persistentID(tag, msg))
		unacked := len(stream.unacked)
		mu.Unlock()
		g.forget(confirmed)
		switch tag {
		case 0: // HeartbeatPing
			if err := send(1, heartbeat); err != nil {
				return err
			}
		case 8: // DataMessageStanza
			p, _ := parsePush(msg)
			p.Raw = msg
			if id := persistentID(tag, msg); id != "" {
				g.remember(id)
			}
			onPush(p)
			if immediateAck(msg) || (unacked > 0 && unacked%mcsAckEvery == 0) {
				if err := send(7, streamAck); err != nil {
					return err
				}
			}
		default:
			slog.Debug("cloud presence: mcs frame", "tag", tag, "frame", hex.EncodeToString(msg))
		}
	}
}

func (g *gcm) remember(id string) {
	if slices.Contains(g.creds.Received, id) {
		return
	}
	g.creds.Received = append(g.creds.Received, id)
	if err := g.keep.Save(&g.creds); err != nil {
		slog.Debug("cloud presence: received push id not saved", "err", err)
	}
}

func (g *gcm) forget(ids []string) {
	if len(ids) == 0 {
		return
	}
	g.creds.Received = slices.DeleteFunc(g.creds.Received, func(id string) bool {
		return slices.Contains(ids, id)
	})
	if err := g.keep.Save(&g.creds); err != nil {
		slog.Debug("cloud presence: confirmed push ids not saved", "err", err)
	}
}

func (g *gcm) ping(ctx context.Context, send func(byte, func(int) []byte) error) {
	for {
		d := time.Duration(g.heartbeat.Load())
		if d <= 0 {
			return
		}
		t := time.NewTimer(d)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
		if send(0, heartbeat) != nil {
			return
		}
	}
}

func (g *gcm) login(received []string) []byte {
	id := strconv.FormatUint(g.creds.AndroidID, 10)
	var setting []byte
	setting = protowire.AppendTag(setting, 1, protowire.BytesType)
	setting = protowire.AppendString(setting, "new_vc")
	setting = protowire.AppendTag(setting, 2, protowire.BytesType)
	setting = protowire.AppendString(setting, "1")
	var m []byte
	m = protowire.AppendTag(m, 1, protowire.BytesType)
	m = protowire.AppendString(m, "chrome-"+gcmChromeVer)
	m = protowire.AppendTag(m, 2, protowire.BytesType)
	m = protowire.AppendString(m, "mcs.android.com")
	m = protowire.AppendTag(m, 3, protowire.BytesType)
	m = protowire.AppendString(m, id)
	m = protowire.AppendTag(m, 4, protowire.BytesType)
	m = protowire.AppendString(m, id)
	m = protowire.AppendTag(m, 5, protowire.BytesType)
	m = protowire.AppendString(m, strconv.FormatUint(g.creds.SecurityToken, 10))
	m = protowire.AppendTag(m, 6, protowire.BytesType)
	m = protowire.AppendString(m, "android-"+strconv.FormatUint(g.creds.AndroidID, 16))
	m = protowire.AppendTag(m, 8, protowire.BytesType)
	m = protowire.AppendBytes(m, setting)
	for _, id := range received {
		m = protowire.AppendTag(m, 10, protowire.BytesType)
		m = protowire.AppendString(m, id)
	}
	m = protowire.AppendTag(m, 12, protowire.VarintType)
	m = protowire.AppendVarint(m, 0)
	m = protowire.AppendTag(m, 14, protowire.VarintType)
	m = protowire.AppendVarint(m, 1)
	m = protowire.AppendTag(m, 16, protowire.VarintType)
	m = protowire.AppendVarint(m, 2)
	m = protowire.AppendTag(m, 17, protowire.VarintType)
	m = protowire.AppendVarint(m, 1)
	return mcsFrame(2, m)
}

func mcsFrame(tag byte, msg []byte) []byte {
	out := []byte{tag}
	out = protowire.AppendVarint(out, uint64(len(msg)))
	return append(out, msg...)
}

func readMCS(r *bufio.Reader) (byte, []byte, error) {
	tag, err := r.ReadByte()
	if err != nil {
		return 0, nil, err
	}
	n, err := binary.ReadUvarint(r)
	if err != nil {
		return 0, nil, err
	}
	buf := make([]byte, n)
	_, err = io.ReadFull(r, buf)
	return tag, buf, err
}

// parsePush reads a DataMessageStanza (mcs.proto): its app_data key/value pairs
// (field 7 = AppData{1: key, 2: value}) carry "type" and base64 "proto_data".
func parsePush(b []byte) (push, bool) {
	var p push
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return p, false
		}
		b = b[n:]
		if num == 7 && typ == protowire.BytesType {
			appData, m := protowire.ConsumeBytes(b)
			b = b[m:]
			key, val := appDataPair(appData)
			switch key {
			case "type":
				p.Type = val
			case "proto_data":
				if dec, err := base64.StdEncoding.DecodeString(val); err == nil {
					p.ProtoData = dec
				}
			}
			continue
		}
		if num == 21 && typ == protowire.BytesType {
			data, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return p, false
			}
			p.Data = data
			b = b[m:]
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			return p, false
		}
		b = b[m:]
	}
	return p, p.Type != ""
}

func appDataPair(b []byte) (key, val string) {
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return
		}
		b = b[n:]
		if typ == protowire.BytesType {
			s, m := protowire.ConsumeBytes(b)
			b = b[m:]
			switch num {
			case 1:
				key = string(s)
			case 2:
				val = string(s)
			}
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			return
		}
		b = b[m:]
	}
	return
}
