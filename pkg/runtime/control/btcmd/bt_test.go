package btcmd

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/bluetooth/a2dp"
	"github.com/ygelfand/libcountertop/pkg/bluetooth/hci"
	"github.com/ygelfand/libcountertop/pkg/bluetooth/pair"
)

type sink struct {
	thumb    string
	art      uint16
	attrs    []uint32
	found    []hci.Found
	dialed   string
	room     map[string]bool
	offset   int
	outputs  []a2dp.Output
	incoming []a2dp.Incoming
	radio    hci.RadioState
}

func (s *sink) SetInRoom(address string, on bool) error {
	if s.room == nil {
		s.room = map[string]bool{}
	}
	s.room[address] = on
	return nil
}

func (s *sink) SetOffset(_ string, ms int) error { s.offset = ms; return nil }

func TestASpeakersDelayIsAdjusted(t *testing.T) {
	s := &sink{}
	if _, err := Run(s, "x")([]string{"out", "offset", "AA:BB:CC:DD:EE:FF", "-40"}); err != nil {
		t.Fatal(err)
	}
	if s.offset != -40 {
		t.Errorf("offset %d, want -40", s.offset)
	}
	if _, err := Run(s, "x")([]string{"out", "offset", "AA:BB:CC:DD:EE:FF", "soon"}); err == nil {
		t.Error("an offset that is not a number was taken")
	}
}

func TestASpeakerIsMarkedInThisRoom(t *testing.T) {
	s := &sink{}
	if _, err := Run(s, "x")([]string{"out", "room", "AA:BB:CC:DD:EE:FF", "on"}); err != nil {
		t.Fatal(err)
	}
	if !s.room["AA:BB:CC:DD:EE:FF"] {
		t.Errorf("rooms %v", s.room)
	}
	if _, err := Run(s, "x")([]string{"out", "room", "AA:BB:CC:DD:EE:FF", "maybe"}); err == nil {
		t.Error("a room that is neither on nor off was taken")
	}
}

func (*sink) Looking()                           {}
func (*sink) Look(uint16)                        {}
func (*sink) Hello()                             {}
func (s *sink) Thumbnail(h string)               { s.thumb = h }
func (s *sink) Art(psm uint16)                   { s.art = psm }
func (*sink) Browsing()                          {}
func (*sink) Queue()                             {}
func (*sink) Dump(time.Duration) (string, error) { return "dumped", nil }
func (s *sink) Attributes(ids ...uint32)         { s.attrs = ids }

func (s *sink) Inquire(context.Context, time.Duration) ([]hci.Found, error) { return s.found, nil }

func (s *sink) Connect(
	address string,
) error {
	s.dialed = address
	return nil
}
func (*sink) Forget(string) error      { return nil }
func (*sink) Disconnect(string) error  { return nil }
func (s *sink) Outputs() []a2dp.Output { return s.outputs }

func (s *sink) Incoming() []a2dp.Incoming { return s.incoming }

func (s *sink) Radio() (hci.RadioState, error) { return s.radio, nil }

func TestTheRadioShowsScanningLinksSourcesAndSpeakers(t *testing.T) {
	s := &sink{
		radio: hci.RadioState{
			Address: "80:30:49:CD:E4:EE", Name: "pengu", PageScan: true,
			PageInterval: 1280 * time.Millisecond, PageWindow: 11250 * time.Microsecond,
			Buffers: 8, Free: 6, Packet: 1021, Shared: true,
			Links:    []hci.LinkState{{Handle: 1, Held: 2, Share: 4, RSSI: -60}},
			Problems: []string{"link 0x0001 supervision: refused"},
		},
		incoming: []a2dp.Incoming{{Handle: 1, Address: "AA", Name: "athena", Selected: true}},
		outputs: []a2dp.Output{{Address: "BB", Name: "cube", Linked: true, Stage: "streaming",
			Handle: 2, Absolute: true}},
	}
	got, err := Run(s, "x")([]string{"radio"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"page      scan on", "held 2 of 4", "source 0x0001",
		"speaker 0x0002", "absolute true", "BLE shares them", "unread    link 0x0001"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is missing from:\n%s", want, got)
		}
	}
}

func TestScanningMarksTheAudioDevices(t *testing.T) {
	s := &sink{found: []hci.Found{
		{
			Address: pair.Addr{1, 2, 3, 4, 5, 6},
			Class:   [3]byte{0x14, 0x04, 0x24},
			RSSI:    -50,
			Name:    "Speaker",
		},
		{Address: pair.Addr{6, 5, 4, 3, 2, 1}, Class: [3]byte{0x0c, 0x02, 0x5a}, RSSI: -70},
	}}
	out, err := Run(s, "x")([]string{"out", "scan", "3"})
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], "audio  Speaker") ||
		!strings.Contains(lines[1], "other") {
		t.Errorf("scan printed %q", out)
	}
	if _, err := Run(s, "x")([]string{"out", "scan", "90"}); err == nil {
		t.Error("a ninety second scan was accepted")
	}
}

func TestConnectingNamesTheAddress(t *testing.T) {
	s := &sink{}
	if _, err := Run(s, "x")([]string{"out", "connect", "66:55:44:33:22:11"}); err != nil ||
		s.dialed != "66:55:44:33:22:11" {
		t.Errorf("%v, dialed %q", err, s.dialed)
	}
	if _, err := Run(s, "x")([]string{"out", "connect"}); err == nil {
		t.Error("connecting to nothing was accepted")
	}
}

func TestListingOutputs(t *testing.T) {
	out, _ := Run(&sink{}, "x")([]string{"out"})
	if !strings.Contains(out, "no speaker") {
		t.Errorf("an empty list printed %q", out)
	}
	s := &sink{
		outputs: []a2dp.Output{{Address: "66:55:44:33:22:11", Name: "Speaker", Stage: "streaming"}},
	}
	if out, _ := Run(s, "x")([]string{"out"}); !strings.Contains(out, "streaming") {
		t.Errorf("printed %q", out)
	}
}

func TestSevenDigitsAreAnImageAndHexIsAChannel(t *testing.T) {
	s := &sink{}
	run := Run(s, "test")
	if _, err := run([]string{"art", "1234567"}); err != nil || s.thumb != "1234567" {
		t.Errorf("handle: %v, asked for %q", err, s.thumb)
	}
	if _, err := run([]string{"art", "0x1005"}); err != nil || s.art != 0x1005 {
		t.Errorf("channel: %v, asked for %#x", err, s.art)
	}
}

func TestTheLogTagIsNamed(t *testing.T) {
	out, err := Run(&sink{}, "lanovod")([]string{"browse"})
	if err != nil || !strings.Contains(out, "adb logcat -s lanovod") {
		t.Errorf("%q, %v", out, err)
	}
}

func TestAnUnknownVerbFails(t *testing.T) {
	for _, args := range [][]string{nil, {"nonesuch"}} {
		if _, err := Run(&sink{}, "x")(args); err == nil {
			t.Errorf("%v was accepted", args)
		}
	}
}

func TestAttributesDefaultToCoverArt(t *testing.T) {
	s := &sink{}
	if _, err := Run(s, "x")([]string{"attrs"}); err != nil || len(s.attrs) != 1 {
		t.Errorf("%v, asked for %v", err, s.attrs)
	}
}
