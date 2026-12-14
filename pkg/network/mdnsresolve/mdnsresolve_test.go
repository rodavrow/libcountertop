package mdnsresolve

import (
	"net"
	"testing"

	"github.com/miekg/dns"
)

func reply(t *testing.T, records ...dns.RR) []byte {
	t.Helper()
	m := new(dns.Msg)
	m.Response = true
	m.Answer = records
	b, err := m.Pack()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func a(name, ip string) dns.RR {
	return &dns.A{
		Hdr: dns.RR_Header{Name: name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 120},
		A:   net.ParseIP(ip),
	}
}

func TestTheHostsAddressIsTakenFromTheAnswer(t *testing.T) {
	got, ok := answerA(
		reply(t, a("Other.local.", "10.0.0.2"), a("Leader.local.", "10.0.0.9")),
		"leader.local.",
	)
	if !ok || got.String() != "10.0.0.9" {
		t.Errorf("got %v %v", got, ok)
	}
}

func TestAnAnswerForAnotherHostIsIgnored(t *testing.T) {
	if got, ok := answerA(reply(t, a("other.local.", "10.0.0.2")), "leader.local."); ok {
		t.Errorf("took %v", got)
	}
}
