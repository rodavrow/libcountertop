package hls

import (
	"bytes"
	"testing"
)

type cut struct {
	at int64
	au [][]byte
}

func cutAll(pes []struct {
	pts int64
	es  []byte
},
) []cut {
	var out []cut
	c := &pictureCutter{emit: func(at int64, au [][]byte) {
		copied := make([][]byte, len(au))
		for i, n := range au {
			copied[i] = append([]byte(nil), n...)
		}
		out = append(out, cut{at, copied})
	}}
	for _, p := range pes {
		c.take(p.pts, p.es)
	}
	c.end()
	return out
}

func TestAPESStartingMidPictureFinishesThePreviousOne(t *testing.T) {
	got := cutAll([]struct {
		pts int64
		es  []byte
	}{
		{100, []byte{0, 0, 0, 1, 0x65, 0xaa, 0xbb}},
		{200, []byte{0xcc, 0xdd, 0, 0, 0, 1, 0x41, 0xee}},
	})
	if len(got) != 2 {
		t.Fatalf("got %d pictures, want 2", len(got))
	}
	if got[0].at != 100 || !bytes.Equal(got[0].au[0], []byte{0x65, 0xaa, 0xbb, 0xcc, 0xdd}) {
		t.Errorf("first picture %d %x", got[0].at, got[0].au)
	}
	if got[1].at != 200 || !bytes.Equal(got[1].au[0], []byte{0x41, 0xee}) {
		t.Errorf("second picture %d %x", got[1].at, got[1].au)
	}
}

func TestAStartCodeSplitAcrossPESStillCuts(t *testing.T) {
	got := cutAll([]struct {
		pts int64
		es  []byte
	}{
		{100, []byte{0, 0, 0, 1, 0x65, 0xaa, 0, 0}},
		{200, []byte{1, 0x41, 0xee}},
	})
	if len(got) != 2 {
		t.Fatalf("got %d pictures, want 2", len(got))
	}
	if !bytes.Equal(got[0].au[0], []byte{0x65, 0xaa}) ||
		!bytes.Equal(got[1].au[0], []byte{0x41, 0xee}) {
		t.Errorf("pictures %x %x", got[0].au, got[1].au)
	}
}

func TestALeadingDelimiterIsDropped(t *testing.T) {
	got := cutAll([]struct {
		pts int64
		es  []byte
	}{
		{100, []byte{0, 0, 0, 1, 0x09, 0xf0, 0, 0, 0, 1, 0x65, 0xaa}},
	})
	if len(got) != 1 || len(got[0].au) != 1 || got[0].au[0][0] != 0x65 {
		t.Fatalf("got %x", got)
	}
}
