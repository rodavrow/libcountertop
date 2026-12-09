package settings

import (
	"context"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/bluetooth/a2dp"
	"github.com/ygelfand/libcountertop/pkg/bluetooth/hci"
	"github.com/ygelfand/libcountertop/pkg/bluetooth/pair"
	"github.com/ygelfand/libcountertop/pkg/display/menu"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/say"
)

type fakeOut struct {
	outputs   []a2dp.Output
	also      bool
	mediaOnly bool
	did       []string
	trim      int
	auto      *bool
	room      *bool
	offset    int
}

func (f *fakeOut) Outputs() []a2dp.Output { return f.outputs }
func (f *fakeOut) Inquire(context.Context, time.Duration) ([]hci.Found, error) {
	return nil, nil
}
func (f *fakeOut) Connect(a string) error    { f.did = append(f.did, "connect "+a); return nil }
func (f *fakeOut) Disconnect(a string) error { f.did = append(f.did, "disconnect "+a); return nil }
func (f *fakeOut) Forget(a string) error     { f.did = append(f.did, "forget "+a); return nil }
func (f *fakeOut) SetAutoconnect(_ string, on bool) error {
	f.auto = &on
	return nil
}
func (f *fakeOut) SetTrim(_ string, db int) error   { f.trim = db; return nil }
func (f *fakeOut) SetOffset(_ string, ms int) error { f.offset = ms; return nil }
func (f *fakeOut) SetInRoom(_ string, on bool) error {
	f.room = &on
	return nil
}
func (f *fakeOut) AlsoHere() bool            { return f.also }
func (f *fakeOut) SetAlsoHere(on bool) error { f.also = on; return nil }

func (f *fakeOut) MediaOnly() bool            { return f.mediaOnly }
func (f *fakeOut) SetMediaOnly(on bool) error { f.mediaOnly = on; return nil }
func (f *fakeOut) WatchOutputs(func())        {}

var (
	headphonesAt = pair.Addr{1, 2, 3, 4, 5, 6}
	speakerAt    = pair.Addr{6, 5, 4, 3, 2, 1}
	phoneAt      = pair.Addr{9, 9, 9, 9, 9, 9}
)

func TestThePageListsSpeakersAndNearbyAudioDevices(t *testing.T) {
	out := &fakeOut{outputs: []a2dp.Output{
		{Address: speakerAt.String(), Name: "Kitchen", Linked: true, Playing: true,
			Stage: "streaming", Autoconnect: true},
	}}
	p := NewBluetoothOutPage(out, shell.New())
	p.scanned = true
	p.found = []hci.Found{
		{Address: headphonesAt, Class: [3]byte{0x18, 0x04, 0x24}, Name: "Headphones"},
		{Address: speakerAt, Class: [3]byte{0x14, 0x04, 0x24}, Name: "Kitchen"},
		{Address: phoneAt, Class: [3]byte{0x0c, 0x02, 0x5a}, Name: "Phone"},
	}

	rows, acts := p.list()
	if len(rows) != 5 {
		t.Fatalf("%d rows: %+v", len(rows), rows)
	}
	if rows[0].Kind != menu.Toggle || rows[0].On {
		t.Errorf("the first row is %+v, want the also-play-here switch off", rows[0])
	}
	if rows[1].Kind != menu.Toggle || rows[1].Label != say.T("bluetooth.out.media_only") {
		t.Errorf("the second row is %+v, want the media-only switch", rows[1])
	}
	if rows[2].Label != "Kitchen" || rows[2].Value != say.T("bluetooth.out.playing") ||
		rows[2].Open == nil {
		t.Errorf("the speaker row reads %+v", rows[2])
	}
	if rows[4].Label != "Headphones" || rows[4].Glyph != "mdi:headphones" {
		t.Errorf("the nearby row reads %+v", rows[4])
	}

	acts[0](0)
	if !out.also {
		t.Error("the switch did not turn also playing here on")
	}
	acts[1](0)
	if !out.mediaOnly {
		t.Error("the switch did not turn media only on")
	}
	acts[4](0)
	if len(out.did) != 1 || out.did[0] != "connect "+headphonesAt.String() {
		t.Errorf("tapping the headphones did %v", out.did)
	}
}

func TestASpeakersPage(t *testing.T) {
	out := &fakeOut{outputs: []a2dp.Output{
		{Address: speakerAt.String(), Name: "Kitchen", Linked: true, Stage: "streaming",
			Autoconnect: true, Trim: -6, Offset: 30, Delay: 180 * time.Millisecond},
	}}
	p := NewBluetoothOutPage(out, shell.New())
	page := p.speaker(speakerAt.String())
	if page.Title != "Kitchen" {
		t.Errorf("titled %q", page.Title)
	}

	rows, acts := page.Build()
	if len(rows) != 7 {
		t.Fatalf("%d rows", len(rows))
	}
	if rows[5].Kind != menu.Slider || rows[5].Value != "30 ms" {
		t.Errorf("the delay adjustment reads %+v", rows[5])
	}
	if rows[3].Kind != menu.Toggle || rows[3].On {
		t.Errorf("in this room reads %+v", rows[3])
	}
	if rows[4].Value != "180 ms" {
		t.Errorf("the delay reads %+v", rows[4])
	}
	if rows[0].Label != say.T("bluetooth.out.disconnect") {
		t.Errorf("a linked speaker offers %q", rows[0].Label)
	}
	if rows[1].Kind != menu.Toggle || !rows[1].On {
		t.Errorf("autoconnect reads %+v", rows[1])
	}
	if rows[2].Kind != menu.Slider || rows[2].Value != "-6 dB" {
		t.Errorf("the level reads %+v", rows[2])
	}

	acts[0](0)
	acts[1](0)
	acts[2](100)
	acts[3](0)
	acts[5](100)
	acts[6](0)
	want := []string{"disconnect " + speakerAt.String(), "forget " + speakerAt.String()}
	if len(out.did) != 2 || out.did[0] != want[0] || out.did[1] != want[1] {
		t.Errorf("did %v, want %v", out.did, want)
	}
	if out.auto == nil || *out.auto || out.trim != 0 {
		t.Errorf("autoconnect %v, level %d dB", out.auto, out.trim)
	}
	if out.offset != 200 {
		t.Errorf("the delay adjustment at the far end saved %d ms, want 200", out.offset)
	}
	if out.room == nil || !*out.room {
		t.Errorf("in this room set to %v, want on", out.room)
	}
}

func TestAScanThatFindsNothingSaysSo(t *testing.T) {
	p := NewBluetoothOutPage(&fakeOut{}, shell.New())
	p.scanned = true

	rows, _ := p.list()
	if len(rows) != 4 || rows[3].Label != say.T("bluetooth.out.none") {
		t.Errorf("rows %+v", rows)
	}
}
