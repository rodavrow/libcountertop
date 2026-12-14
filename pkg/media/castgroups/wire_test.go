package castgroups

import (
	"bytes"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
)

func unhex(t *testing.T, parts ...string) []byte {
	t.Helper()
	b, err := hex.DecodeString(strings.Join(parts, ""))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

const (
	testGroup = "11111111-2222-4333-8444-555555555555"
	testUDN   = "66666666-7777-4888-9999-aaaaaaaaaaaa"
	testCloud = "0123456789ABCDEF0123456789ABCDEF"
)

func TestHelloMatchesTheLayoutALeaderAccepts(t *testing.T) {
	got := Hello{
		Group:     testGroup,
		AudioPort: 10002,
		Name:      "athena",
		UDN:       testUDN,
		Volume:    0.5,
		CloudID:   testCloud,
	}.Marshal()
	inner := unhex(t,
		"0a24", hex.EncodeToString([]byte(testGroup)),
		"10924e",
		"1a06", hex.EncodeToString([]byte("athena")),
		"2224", hex.EncodeToString([]byte(testUDN)),
		"2d0000003f",
		"3000",
		"4220", hex.EncodeToString([]byte(testCloud)),
	)
	want := protowire.AppendBytes([]byte{0x0a}, inner)
	if !bytes.Equal(got, want) {
		t.Errorf("hello\n got %x\nwant %x", got, want)
	}
}

func TestHelloCarriesCapabilitiesOnlyWhenKnown(t *testing.T) {
	got := Hello{Group: testGroup, Capabilities: 196612}.Marshal()
	if !bytes.Contains(got, unhex(t, "3884800c")) {
		t.Errorf("capabilities missing from %x", got)
	}
}

func TestHelloCarriesTheTimeSyncPortOnlyWhenKnown(t *testing.T) {
	with := Hello{Group: testGroup, TimeSyncPort: 10001}.Marshal()
	if !bytes.Contains(with, unhex(t, "58914e")) {
		t.Errorf("time sync port missing from %x", with)
	}
	if bytes.Contains(Hello{Group: testGroup}.Marshal(), []byte{0x58}) {
		t.Error("time sync port sent without one")
	}
}

func TestStartTakesItsOriginFromTheLeader(t *testing.T) {
	origin := 62770119 * time.Microsecond
	var s []byte
	s = protowire.AppendTag(s, 1, protowire.VarintType)
	s = protowire.AppendVarint(s, 2)
	s = protowire.AppendTag(s, 15, protowire.VarintType)
	s = protowire.AppendVarint(s, uint64(origin/time.Microsecond))
	c, err := ParseControl(appendBytes(nil, fieldStart, s))
	if err != nil {
		t.Fatal(err)
	}
	if c.Start.Origin != origin {
		t.Errorf("origin %v, want %v", c.Start.Origin, origin)
	}
}

func TestStartGivesTheStreamItsKeyAndCodec(t *testing.T) {
	key := unhex(t, "00112233445566778899aabbccddeeff")
	opus := unhex(t, "4f707573486561640102380180bb0000000000")
	body := unhex(t,
		"0814100618042004280230", "80f702",
		"3a13", hex.EncodeToString(opus),
		"4000", "48d005",
		"5210", hex.EncodeToString(key),
		"65f19ae23e", "6801", "7800",
	)
	c, err := ParseControl(append(unhex(t, "2243"), body...))
	if err != nil {
		t.Fatal(err)
	}
	s := c.Start
	if s == nil {
		t.Fatal("no start")
	}
	if s.Stream != 20 || s.SampleRate != 48000 {
		t.Errorf("stream %d rate %d", s.Stream, s.SampleRate)
	}
	if !bytes.Equal(s.Key, key) || !bytes.Equal(s.Codec, opus) {
		t.Errorf("key %x codec %x", s.Key, s.Codec)
	}
	if s.Volume < 0.44 || s.Volume > 0.45 {
		t.Errorf("volume %v", s.Volume)
	}
	if s.Origin != 0 {
		t.Errorf("origin %v from a zero field", s.Origin)
	}
}

func TestPlaybackMessagesAreRecognised(t *testing.T) {
	cases := []struct {
		name  string
		frame string
		check func(Control) bool
	}{
		{"pause", "3200", func(c Control) bool { return c.Pause != nil }},
		{"stop", "2a00", func(c Control) bool { return c.Stop != nil }},
		{"resume", "3a0810a0cb9801189a0a", func(c Control) bool {
			return c.Resume != nil && c.Resume.Paused == 2500*time.Millisecond &&
				c.Resume.First == 1306
		}},
		{"new stream resume", "3a0410001800", func(c Control) bool {
			return c.Resume != nil && *c.Resume == Resume{}
		}},
		{"stream volume", "8a01050d0000803f", func(c Control) bool {
			return c.StreamVolume != nil && *c.StreamVolume == 1
		}},
		{"muted", "5a020801", func(c Control) bool { return c.Muted != nil && *c.Muted }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, err := ParseControl(unhex(t, tc.frame))
			if err != nil {
				t.Fatal(err)
			}
			if !tc.check(c) {
				t.Errorf("parsed %+v", c)
			}
		})
	}
}

func TestConnectMatchesTheLeadersOwnReply(t *testing.T) {
	want := unhex(t, "ca0128", "0a24", hex.EncodeToString([]byte(testGroup)), "1801")
	got := Connect{Group: testGroup, LeaderTimeSync: true}.Marshal()
	if !bytes.Equal(got, want) {
		t.Fatalf("connect\n got %x\nwant %x", got, want)
	}
	c, err := ParseControl(want)
	if err != nil || c.Connect == nil || c.Connect.Group != testGroup || !c.Connect.LeaderTimeSync {
		t.Errorf("parsed %+v %v", c.Connect, err)
	}
}

func TestVolumeIsSentInTheLayoutTheLeaderSends(t *testing.T) {
	got := Volume{Level: 0.25, Muted: true}.Marshal()
	want := unhex(t, "5207", "0d0000803e", "1001")
	if !bytes.Equal(got, want) {
		t.Fatalf("volume\n got %x\nwant %x", got, want)
	}
	c, err := ParseControl(got)
	if err != nil || c.Volume == nil || c.Volume.Level != 0.25 || !c.Volume.Muted {
		t.Errorf("parsed %+v %v", c.Volume, err)
	}
}

func TestUnknownFieldsAreSkipped(t *testing.T) {
	c, err := ParseControl(unhex(t, "8a0200", "3200"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Pause == nil {
		t.Error("pause lost after an unknown field")
	}
}

func TestCommonTimeNamesTheClockSource(t *testing.T) {
	body := unhex(t,
		"08b5ef94c2b201",
		"15976cc343",
		"1a20", hex.EncodeToString([]byte(testCloud)),
		"210000000000000000",
	)
	c, err := ParseControl(append(unhex(t, "da01", "37"), body...))
	if err != nil {
		t.Fatal(err)
	}
	if c.CommonTime == nil || c.CommonTime.Master != testCloud {
		t.Fatalf("common time %+v", c.CommonTime)
	}
	if c.CommonTime.Clock <= 0 {
		t.Errorf("clock %v", c.CommonTime.Clock)
	}
}

func TestNamespaceAndMediaMessagesKeepTheirJSON(t *testing.T) {
	ns := "urn:x-cast:com.google.cast.multizone"
	js := `{"type":"MULTIZONE_STATUS"}`
	inner := appendString(nil, 2, ns)
	inner = appendString(inner, 3, js)
	inner = protowire.AppendTag(inner, 4, protowire.VarintType)
	inner = protowire.AppendVarint(inner, 1)
	frame := appendBytes(nil, fieldNamespace, inner)
	frame = appendBytes(frame, fieldMedia, appendString(nil, 1, "{}"))
	c, err := ParseControl(frame)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Namespace) != 1 || c.Namespace[0].Namespace != ns || c.Namespace[0].JSON != js {
		t.Errorf("namespace %+v", c.Namespace)
	}
	if len(c.Media) != 1 || c.Media[0] != "{}" {
		t.Errorf("media %q", c.Media)
	}
}

func TestATruncatedMessageIsAnError(t *testing.T) {
	if _, err := ParseControl(unhex(t, "2243081410")); err == nil {
		t.Error("no error")
	}
}

func TestFramesRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteFrame(&buf, []byte("abc")); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(buf.Bytes(), []byte{0, 3, 'a', 'b', 'c'}) {
		t.Errorf("frame %x", buf.Bytes())
	}
	got, err := ReadFrame(&buf)
	if err != nil || string(got) != "abc" {
		t.Errorf("read %q %v", got, err)
	}
}

func TestAnOversizedFrameIsRefused(t *testing.T) {
	err := WriteFrame(&bytes.Buffer{}, make([]byte, maxFrame+1))
	if !errors.Is(err, ErrFrameTooLarge) {
		t.Errorf("err %v", err)
	}
}
