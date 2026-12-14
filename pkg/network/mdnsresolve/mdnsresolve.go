package mdnsresolve

import (
	"context"
	"net"
	"net/netip"
	"strings"
	"time"

	"github.com/miekg/dns"
)

const (
	group      = "224.0.0.251:5353"
	wait       = time.Second
	unicastBit = 1 << 15
	packetMost = 9000
)

func IPv4(ctx context.Context, host string) (netip.Addr, bool) {
	if host == "" {
		return netip.Addr{}, false
	}
	name := dns.Fqdn(host)
	q := new(dns.Msg)
	q.SetQuestion(name, dns.TypeA)
	q.RecursionDesired = false
	q.Question[0].Qclass |= unicastBit
	query, err := q.Pack()
	if err != nil {
		return netip.Addr{}, false
	}
	to, err := net.ResolveUDPAddr("udp4", group)
	if err != nil {
		return netip.Addr{}, false
	}
	conn, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return netip.Addr{}, false
	}
	defer conn.Close()
	deadline := time.Now().Add(wait)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = conn.SetDeadline(deadline)
	if _, err := conn.WriteToUDP(query, to); err != nil {
		return netip.Addr{}, false
	}
	buf := make([]byte, packetMost)
	for {
		n, _, err := conn.ReadFromUDP(buf)
		if err != nil {
			return netip.Addr{}, false
		}
		if a, ok := answerA(buf[:n], name); ok {
			return a, true
		}
	}
}

func answerA(packet []byte, name string) (netip.Addr, bool) {
	var m dns.Msg
	if m.Unpack(packet) != nil {
		return netip.Addr{}, false
	}
	for _, rr := range append(m.Answer, m.Extra...) {
		a, ok := rr.(*dns.A)
		if !ok || !strings.EqualFold(a.Hdr.Name, name) {
			continue
		}
		if addr, ok := netip.AddrFromSlice(a.A.To4()); ok {
			return addr, true
		}
	}
	return netip.Addr{}, false
}
