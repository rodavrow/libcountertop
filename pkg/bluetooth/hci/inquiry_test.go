package hci

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/ygelfand/libcountertop/pkg/bluetooth/pair"
)

var speakerAt = pair.Addr{0x11, 0x22, 0x33, 0x44, 0x55, 0x66}

func TestAnExtendedResultCarriesTheName(t *testing.T) {
	params := []byte{1}
	params = append(params, speakerAt[:]...)
	params = append(params, 0x01, 0x00, 0x14, 0x04, 0x24, 0x00, 0x00, 0xc4)
	eir := []byte{0x02, 0x01, 0x06, 0x08, 0x09, 'S', 'p', 'e', 'a', 'k', 'e', 'r'}
	params = append(params, append(eir, make([]byte, 240-len(eir))...)...)

	got := parseInquiry(event{Code: eventInquiryExtended, Params: params})
	if len(got) != 1 {
		t.Fatalf("%d results", len(got))
	}
	f := got[0]
	if f.Address != speakerAt || f.Name != "Speaker" || f.RSSI != -60 || !f.Audio() {
		t.Errorf("read %+v", f)
	}
}

func TestResultsWithSignalStrengthAreArrays(t *testing.T) {
	other := pair.Addr{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}
	params := []byte{2}
	params = append(params, speakerAt[:]...)
	params = append(params, other[:]...)
	params = append(params, 1, 1, 0, 0)
	params = append(params, 0x14, 0x04, 0x24, 0x0c, 0x02, 0x5a)
	params = append(params, 0, 0, 0, 0)
	params = append(params, 0xc4, 0xb0)

	got := parseInquiry(event{Code: eventInquiryRSSI, Params: params})
	if len(got) != 2 {
		t.Fatalf("%d results", len(got))
	}
	if got[0].Address != speakerAt || !got[0].Audio() || got[0].RSSI != -60 {
		t.Errorf("first read %+v", got[0])
	}
	if got[1].Address != other || got[1].Audio() || got[1].RSSI != -80 {
		t.Errorf("second read %+v", got[1])
	}
}

func TestAPlainResult(t *testing.T) {
	params := []byte{1}
	params = append(params, speakerAt[:]...)
	params = append(params, 1, 0, 0, 0x18, 0x04, 0x20, 0, 0)

	got := parseInquiry(event{Code: eventInquiryResult, Params: params})
	if len(got) != 1 || got[0].Class != [3]byte{0x18, 0x04, 0x20} {
		t.Errorf("read %+v", got)
	}
}

func TestATruncatedResultIsDropped(t *testing.T) {
	if got := parseInquiry(event{Code: eventInquiryRSSI, Params: []byte{2, 1, 2, 3}}); got != nil {
		t.Errorf("read %+v", got)
	}
}

func TestAShortNameStandsInForAMissingOne(t *testing.T) {
	if got := eirName([]byte{0x04, 0x08, 'S', 'p', 'k', 0x00}); got != "Spk" {
		t.Errorf("read %q", got)
	}
	if got := eirName([]byte{0x09, 0x09, 'S'}); got != "" {
		t.Errorf("an overrunning structure read as %q", got)
	}
}

func TestOurInquiryResponseCarriesOurName(t *testing.T) {
	out := inquiryResponse("Kitchen Display")
	if len(out) != 1+240 || out[0] != fecRequired {
		t.Fatalf("%d bytes starting %#02x", len(out), out[0])
	}
	if got := eirName(out[1:]); got != "Kitchen Display" {
		t.Errorf("our own scan reads the name as %q", got)
	}
}

func TestALongNameIsShortenedOnACharacter(t *testing.T) {
	name := strings.Repeat("é", 200)
	out := inquiryResponse(name)
	if out[2] != eirShortName {
		t.Errorf("a %d byte name went out as type %#02x", len(name), out[2])
	}
	got := eirName(out[1:])
	if !utf8.ValidString(got) || len(got) > 238 || !strings.HasPrefix(name, got) {
		t.Errorf("shortened to %d bytes, valid %v", len(got), utf8.ValidString(got))
	}
}

func TestTheNameRequestUsesWhatTheInquiryReported(t *testing.T) {
	params := []byte{1}
	params = append(params, speakerAt[:]...)
	params = append(params, 0x02, 0x00, 0x14, 0x04, 0x24, 0x34, 0x12, 0xc4)
	params = append(params, make([]byte, 240)...)
	f := parseInquiry(event{Code: eventInquiryExtended, Params: params})[0]

	got := nameRequest(f)
	want := append(append([]byte(nil), speakerAt[:]...), 0x02, 0x00, 0x34, 0x12|clockValid)
	if string(got) != string(want) {
		t.Errorf("asked with % x, want % x", got, want)
	}
}

func TestSignalStrengthResultsKeepEachClock(t *testing.T) {
	other := pair.Addr{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}
	params := []byte{2}
	params = append(params, speakerAt[:]...)
	params = append(params, other[:]...)
	params = append(params, 1, 2, 0, 0)
	params = append(params, 0x14, 0x04, 0x24, 0x0c, 0x02, 0x5a)
	params = append(params, 0x11, 0x22, 0x33, 0x44)
	params = append(params, 0xc4, 0xb0)

	got := parseInquiry(event{Code: eventInquiryRSSI, Params: params})
	if got[1].scanMode != 2 || got[1].clock != [2]byte{0x33, 0x44} {
		t.Errorf("second read mode %d clock % x", got[1].scanMode, got[1].clock)
	}
}

func TestOnlyTheNamelessAreAskedAgain(t *testing.T) {
	other := pair.Addr{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}
	got := unnamed(map[pair.Addr]Found{
		speakerAt: {Address: speakerAt, Name: "Speaker"},
		other:     {Address: other},
	})
	if len(got) != 1 || got[0].Address != other {
		t.Errorf("asked again for %+v", got)
	}
}
