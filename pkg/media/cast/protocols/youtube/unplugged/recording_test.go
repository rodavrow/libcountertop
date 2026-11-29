package unplugged

import (
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/cenc"
)

func TestARecordingStartsAtTheFragmentHoldingThePosition(t *testing.T) {
	frags := []cenc.Fragment{
		{At: 0},
		{At: 5 * time.Second},
		{At: 10 * time.Second},
	}
	cases := map[time.Duration]int{
		0:                       0,
		4 * time.Second:         0,
		5 * time.Second:         1,
		7 * time.Second:         1,
		10 * time.Second:        2,
		10 * time.Minute:        2,
		-100 * time.Millisecond: 0,
	}
	for at, want := range cases {
		if got := fragmentAt(frags, at); got != want {
			t.Errorf("fragmentAt(%s) = %d, want %d", at, got, want)
		}
	}
}

func TestAByteRangeIsReadFromTheAnswer(t *testing.T) {
	start, end, err := span(&byteRange{Start: "1765", End: "7484"})
	if err != nil || start != 1765 || end != 7484 {
		t.Errorf("span = %d %d %v", start, end, err)
	}
	if _, _, err := span(&byteRange{Start: "9", End: "3"}); err == nil {
		t.Error("took a range that ends before it starts")
	}
}

func TestOnlyAnIndexedNonLiveTitleIsARecording(t *testing.T) {
	r := &byteRange{Start: "0", End: "1"}
	indexedFormat := &unpluggedFormat{InitRange: r, IndexRange: r}
	var live, vod unpluggedAnswer
	live.VideoDetails.IsLive = true
	if recorded(&live, indexedFormat, indexedFormat) {
		t.Error("a live title read as a recording")
	}
	if !recorded(&vod, indexedFormat, indexedFormat) {
		t.Error("an indexed title was not read as a recording")
	}
	if recorded(&vod, &unpluggedFormat{}, indexedFormat) {
		t.Error("a title without an index read as a recording")
	}
}
