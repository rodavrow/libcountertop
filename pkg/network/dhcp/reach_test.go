package dhcp

import (
	"encoding/binary"
	"net"
	"testing"
)

var (
	ourMAC     = net.HardwareAddr{2, 0, 0, 0, 0, 1}
	gatewayMAC = net.HardwareAddr{2, 0, 0, 0, 0, 9}
	ourIP      = net.IPv4(192, 168, 80, 36)
	gatewayIP  = net.IPv4(192, 168, 80, 1)
)

// arpFrom builds the ARP frame a host at mac and ip would send to the host at to about target.
func arpFrom(
	op uint16,
	mac net.HardwareAddr,
	ip net.IP,
	to net.HardwareAddr,
	target net.IP,
) []byte {
	frame := arpAsk(mac, ip, target)
	copy(frame[0:6], to)
	binary.BigEndian.PutUint16(frame[ethHeader+6:], op)
	return frame
}

func TestAnARPRequestNamesItsSenderAndWhoItAsksFor(t *testing.T) {
	got, ok := readARP(arpAsk(ourMAC, ourIP, gatewayIP))

	if !ok || got.op != arpRequest {
		t.Fatalf("not an ARP request: %+v", got)
	}
	if !got.senderIP.Equal(ourIP) || !got.targetIP.Equal(gatewayIP) || !got.ours(ourMAC) {
		t.Errorf("asked %s from %s (%s)", got.targetIP, got.senderIP, got.senderMAC)
	}
}

func TestAnARPRequestNeedsIPv4AddressesAndAnEthernetAddress(t *testing.T) {
	if arpAsk(ourMAC, net.ParseIP("fe80::1"), gatewayIP) != nil ||
		arpAsk(ourMAC, ourIP, net.ParseIP("fe80::1")) != nil ||
		arpAsk(nil, ourIP, gatewayIP) != nil {
		t.Error("a request was built from addresses ARP cannot carry")
	}
}

func TestOnlyAReplyToUsFromTheAskedHostAnswers(t *testing.T) {
	other := net.IPv4(192, 168, 80, 7)
	for name, c := range map[string]struct {
		frame []byte
		want  bool
	}{
		"its reply to us":       {arpFrom(arpReply, gatewayMAC, gatewayIP, ourMAC, ourIP), true},
		"its reply to another":  {arpFrom(arpReply, gatewayMAC, gatewayIP, gatewayMAC, other), false},
		"its broadcast request": {arpFrom(arpRequest, gatewayMAC, gatewayIP, broadcast, other), false},
		"our request":           {arpAsk(ourMAC, ourIP, gatewayIP), false},
		"another host's reply":  {arpFrom(arpReply, gatewayMAC, other, ourMAC, ourIP), false},
		"a probe for its name":  {arpProbe(gatewayMAC, gatewayIP), false},
		"not ARP":               {make([]byte, ethHeader+arpPayload), false},
		"a short frame":         {[]byte{1, 2, 3}, false},
	} {
		if got := answers(c.frame, ourMAC, gatewayIP); got != c.want {
			t.Errorf("%s: answers = %v, want %v", name, got, c.want)
		}
	}
}
