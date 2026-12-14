package ccs

import (
	"testing"

	"google.golang.org/protobuf/encoding/protowire"
)

func hdsPush(fields map[protowire.Number]string) []byte {
	var raw []byte
	for _, num := range []protowire.Number{1, 2, 3, 4, 5} {
		v, ok := fields[num]
		if !ok {
			continue
		}
		raw = protowire.AppendTag(raw, num, protowire.BytesType)
		raw = protowire.AppendString(raw, v)
	}
	var app []byte
	app = protowire.AppendTag(app, 1, protowire.BytesType)
	app = protowire.AppendString(app, "type")
	app = protowire.AppendTag(app, 2, protowire.BytesType)
	app = protowire.AppendString(app, "HDS_MESSAGE")
	var b []byte
	b = protowire.AppendTag(b, 7, protowire.BytesType)
	b = protowire.AppendBytes(b, app)
	b = protowire.AppendTag(b, 17, protowire.VarintType)
	b = protowire.AppendVarint(b, 2419200)
	b = protowire.AppendTag(b, 21, protowire.BytesType)
	return protowire.AppendBytes(b, raw)
}

func TestAnHDSPushCarriesItsRequest(t *testing.T) {
	p, ok := parsePush(hdsPush(map[protowire.Number]string{
		1: refreshConfig,
		2: "",
		3: "request-1",
		5: "routing-1",
	}))
	if !ok || p.Type != "HDS_MESSAGE" {
		t.Fatalf("push %+v, %v", p, ok)
	}
	h, ok := parseHDS(p.Data)
	if !ok || h.Type != refreshConfig || h.RequestID != "request-1" || h.ReplyURL != "" {
		t.Errorf("hds %+v, %v", h, ok)
	}
}

func TestARefreshConfigRequestRegistersAgain(t *testing.T) {
	m := &Manager{again: make(chan struct{}, 1)}
	p, _ := parsePush(hdsPush(map[protowire.Number]string{1: refreshConfig, 3: "request-1"}))
	m.hds(p.Data)
	select {
	case <-m.again:
	default:
		t.Fatal("no register was asked for")
	}
}

func TestOtherHDSRequestsDoNotRegister(t *testing.T) {
	m := &Manager{again: make(chan struct{}, 1)}
	p, _ := parsePush(
		hdsPush(map[protowire.Number]string{1: "type.googleapis.com/other", 3: "request-2"}),
	)
	m.hds(p.Data)
	select {
	case <-m.again:
		t.Fatal("registered for another request")
	default:
	}
}
