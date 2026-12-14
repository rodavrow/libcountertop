package ccs

import (
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
)

func TestRegisterBody(t *testing.T) {
	body := registerBody("CLOUD123", "gcmtok", "athena")
	dev, _ := protowire.ConsumeBytes(body[func() int {
		_, _, n := protowire.ConsumeTag(body)
		return n
	}():])
	got := map[protowire.Number]string{}
	for b := dev; len(b) > 0; {
		num, typ, n := protowire.ConsumeTag(b)
		b = b[n:]
		s, m := protowire.ConsumeBytes(b)
		b = b[m:]
		if typ != protowire.BytesType {
			t.Fatalf("field %d not bytes", num)
		}
		got[num] = string(s)
	}
	for num, want := range map[protowire.Number]string{1: "CLOUD123", 2: "gcmtok", 4: "athena", 11: "CLOUD123"} {
		if got[num] != want {
			t.Errorf("field %d = %q, want %q", num, got[num], want)
		}
	}
}

func TestWithTimes(t *testing.T) {
	out, err := withTimes(`{"iss":"x@cast-devices.gserviceaccount.com"}`, 100, 3700)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatal(err)
	}
	if m["iat"] != float64(100) || m["exp"] != float64(3700) {
		t.Errorf("times = %v/%v", m["iat"], m["exp"])
	}
	if m["iss"] != "x@cast-devices.gserviceaccount.com" {
		t.Errorf("iss dropped: %v", m["iss"])
	}
}

func registerReply(link uint64) []byte {
	var cfg []byte
	cfg = protowire.AppendTag(cfg, 1, protowire.BytesType)
	cfg = protowire.AppendString(cfg, "0123456789ABCDEF0123456789ABCDEF")
	cfg = protowire.AppendTag(cfg, 2, protowire.VarintType)
	cfg = protowire.AppendVarint(cfg, 120000)
	cfg = protowire.AppendTag(cfg, 3, protowire.VarintType)
	cfg = protowire.AppendVarint(cfg, link)
	cfg = protowire.AppendTag(cfg, 5, protowire.BytesType)
	cfg = protowire.AppendString(cfg, `[{"component":"cast_receiver"}]`)
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.BytesType)
	b = protowire.AppendBytes(b, cfg)
	b = protowire.AppendTag(b, 16, protowire.BytesType)
	b = protowire.AppendBytes(b, []byte{0x10, 0x00})
	return b
}

func TestTheRegisterReplyGivesLinkAndHeartbeat(t *testing.T) {
	for _, tc := range []struct {
		wire uint64
		want linkState
	}{{1, linked}, {2, notLinked}, {3, linkedNetworkChanged}} {
		c, err := parseRegister(registerReply(tc.wire))
		if err != nil {
			t.Fatal(err)
		}
		if c.Link != tc.want || c.Heartbeat != 2*time.Minute {
			t.Errorf("wire %d gave %v, %v", tc.wire, c.Link, c.Heartbeat)
		}
	}
	if _, err := parseRegister([]byte{0x10, 0x01}); err == nil {
		t.Error("a reply without the config message was accepted")
	}
}

func TestReregisteringStaysWithinTenPercent(t *testing.T) {
	for range 1000 {
		d := jittered(reregister)
		if d < reregister*9/10 || d > reregister*11/10 {
			t.Fatalf("jittered to %v", d)
		}
	}
}

func TestParsePush(t *testing.T) {
	pair := func(k, v string) []byte {
		var b []byte
		b = protowire.AppendTag(b, 1, protowire.BytesType)
		b = protowire.AppendString(b, k)
		b = protowire.AppendTag(b, 2, protowire.BytesType)
		b = protowire.AppendString(b, v)
		return b
	}
	var msg []byte
	msg = protowire.AppendTag(msg, 1, protowire.BytesType)
	msg = protowire.AppendString(msg, "id-1")
	msg = protowire.AppendTag(msg, 7, protowire.BytesType)
	msg = protowire.AppendBytes(msg, pair("type", "GET_STATUS"))
	msg = protowire.AppendTag(msg, 7, protowire.BytesType)
	msg = protowire.AppendBytes(
		msg,
		pair("proto_data", base64.StdEncoding.EncodeToString([]byte{1, 2, 3})),
	)

	p, ok := parsePush(msg)
	if !ok {
		t.Fatal("not parsed")
	}
	if p.Type != "GET_STATUS" {
		t.Errorf("type = %q", p.Type)
	}
	if string(p.ProtoData) != "\x01\x02\x03" {
		t.Errorf("proto_data = %x", p.ProtoData)
	}
}
