package ccs

import (
	"slices"
	"testing"

	"google.golang.org/protobuf/encoding/protowire"
)

func dataStanza(id string, last int) []byte {
	var b []byte
	b = protowire.AppendTag(b, 9, protowire.BytesType)
	b = protowire.AppendString(b, id)
	b = protowire.AppendTag(b, 11, protowire.VarintType)
	return protowire.AppendVarint(b, uint64(last))
}

func TestAPushIsConfirmedOnlyAfterTheServerSeesOurAck(t *testing.T) {
	s := &mcsStream{out: 1, acked: map[int][]string{}}
	if got := s.receive(lastStreamID(3, nil), ""); got != nil {
		t.Fatalf("login response confirmed %v", got)
	}
	msg := dataStanza("push-1", 0)
	if got := s.receive(lastStreamID(8, msg), persistentID(8, msg)); got != nil {
		t.Fatalf("the push confirmed itself: %v", got)
	}
	if last := s.send(); last != 2 {
		t.Errorf("ping carried last %d, want 2", last)
	}
	if got := s.receive(1, ""); got != nil {
		t.Errorf("an older stream id confirmed %v", got)
	}
	if got := s.receive(2, ""); !slices.Equal(got, []string{"push-1"}) {
		t.Errorf("confirmed %v", got)
	}
}

func TestIdsCarriedByLoginAreConfirmedByTheLoginResponse(t *testing.T) {
	s := &mcsStream{out: 1, acked: map[int][]string{1: {"old-1", "old-2"}}}
	var resp []byte
	resp = protowire.AppendTag(resp, 6, protowire.VarintType)
	resp = protowire.AppendVarint(resp, 1)
	if got := s.receive(lastStreamID(3, resp), ""); !slices.Equal(got, []string{"old-1", "old-2"}) {
		t.Errorf("confirmed %v", got)
	}
}

func TestLoginCarriesReceivedIds(t *testing.T) {
	g := &gcm{}
	frame := g.login([]string{"old-1", "old-2"})
	var ids []string
	b := frame[2:]
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		b = b[n:]
		if num == 10 && typ == protowire.BytesType {
			v, m := protowire.ConsumeBytes(b)
			ids = append(ids, string(v))
			b = b[m:]
			continue
		}
		b = b[protowire.ConsumeFieldValue(num, typ, b):]
	}
	if !slices.Equal(ids, []string{"old-1", "old-2"}) {
		t.Errorf("login ids %v", ids)
	}
}

func TestAStreamAckIsAnIqSetWithExtension13(t *testing.T) {
	b := streamAck(7)
	if v, _ := varintField(b, 2); v != mcsIqSet {
		t.Errorf("type %d", v)
	}
	if v, _ := varintField(b, 10); v != 7 {
		t.Errorf("last %d", v)
	}
	ext := stringField(b, 7)
	if v, _ := varintField([]byte(ext), 1); v != mcsStreamAckExt {
		t.Errorf("extension %d", v)
	}
}
