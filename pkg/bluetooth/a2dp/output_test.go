package a2dp

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"math"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/audio/mix"
	"github.com/ygelfand/libcountertop/pkg/audio/volume"

	bt "github.com/ygelfand/libcountertop/pkg/bluetooth"
	"github.com/ygelfand/libcountertop/pkg/bluetooth/avdtp"
	"github.com/ygelfand/libcountertop/pkg/bluetooth/avrcp"
	"github.com/ygelfand/libcountertop/pkg/bluetooth/l2cap"
	"github.com/ygelfand/libcountertop/pkg/bluetooth/obex"
	"github.com/ygelfand/libcountertop/pkg/bluetooth/pair"
	"github.com/ygelfand/libcountertop/pkg/bluetooth/sbc"
	"github.com/ygelfand/libcountertop/pkg/media/nowplaying"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type rig struct {
	t     *testing.T
	host  *Sink
	links *connections
	sent  map[uint16][][]byte
	far   map[uint16]*bt.Sink
}

func newRig(t *testing.T) *rig {
	host := testSink()
	host.speakers.path = filepath.Join(t.TempDir(), "speakers.json")
	host.pairs = pair.New(nil)
	r := &rig{t: t, host: host, sent: map[uint16][][]byte{}, far: map[uint16]*bt.Sink{}}
	r.links = &connections{host: host, name: "Display", peers: map[uint16]*connectedPeer{},
		outputs: map[uint16]*output{}}
	host.links = r.links
	r.links.send = func(h uint16, pdu []byte) error {
		r.sent[h] = append(r.sent[h], pdu)
		return nil
	}
	return r
}

func (r *rig) event(code byte, params []byte) {
	r.t.Helper()
	if _, err := r.links.Event(pair.Event{Code: code, Params: params}); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) connect(at pair.Addr, handle uint16) *bt.Sink {
	r.t.Helper()
	params := binary.LittleEndian.AppendUint16([]byte{0}, handle)
	params = append(params, at[:]...)
	r.event(pair.EventConnectionComplete, append(params, pair.LinkACL, 0))
	far := bt.NewSink("Speaker", l2cap.MTUDefault)
	r.far[handle] = far
	return far
}

func (r *rig) deliver() {
	r.t.Helper()
	for steps := 0; ; steps++ {
		if steps > 2000 {
			r.t.Fatal("the links never went quiet")
		}
		moved := false
		for handle, queue := range r.sent {
			if len(queue) == 0 {
				continue
			}
			moved = true
			pdu := queue[0]
			r.sent[handle] = queue[1:]
			f, err := l2cap.ParseFrame(pdu)
			if err != nil {
				r.t.Fatal(err)
			}
			answers, err := r.far[handle].Receive(f)
			if err != nil {
				r.t.Fatal(err)
			}
			for _, a := range answers {
				replies, err := r.links.Data(handle, a.Marshal())
				if err != nil {
					r.t.Fatal(err)
				}
				r.sent[handle] = append(r.sent[handle], replies...)
			}
		}
		if !moved {
			return
		}
	}
}

func (r *rig) engine() *fakeEngine { return r.host.options.Engine.(*fakeEngine) }

func (r *rig) play(periods int) {
	const period = 960
	for p := range periods {
		tone := make([]int16, period*Channels)
		for i := range tone {
			tone[i] = int16(8000 * math.Sin(float64(p*period+i/Channels)*2*math.Pi*1000/Rate))
		}
		parts := []mix.Part{{Samples: tone, Level: 1}}
		for _, o := range r.engine().outputs {
			out := make([]int16, len(tone))
			o.Render(parts, out)
			if err := o.Write(context.Background(), out); err != nil {
				r.t.Fatal(err)
			}
		}
	}
	r.deliver()
}

func (r *rig) quiet(periods int) {
	const period = 960
	for range periods {
		for _, o := range r.engine().outputs {
			out := make([]int16, period*Channels)
			o.Render(nil, out)
			if err := o.Write(context.Background(), out); err != nil {
				r.t.Fatal(err)
			}
		}
	}
	r.deliver()
}

func TestASuspendThatNeverWentOutStillLetsSoundThrough(t *testing.T) {
	r := newRig(t)
	r.host.speakers.remember(kitchenAt.String())
	r.host.pairs.Dial(kitchenAt)
	const handle = 0x40
	far := r.connect(kitchenAt, handle)
	r.event(pair.EventEncryptionChange, []byte{0, handle, 0, 1})
	r.deliver()
	r.play(1)

	send := r.links.send
	r.links.send = func(uint16, []byte) error { return errors.New("the queue is full") }
	r.quiet(1)
	r.links.send = send

	count, _ := frames(t, far)
	before := *count
	r.play(5)
	if o := r.links.outputs[handle]; !o.playing() || *count == before {
		t.Errorf("after a lost suspend: stage %v, %d new frames", o.source.Stage(), *count-before)
	}
}

func TestAStartThatNeverWentOutIsSentAgain(t *testing.T) {
	r := newRig(t)
	r.host.speakers.remember(kitchenAt.String())
	r.host.pairs.Dial(kitchenAt)
	const handle = 0x40
	far := r.connect(kitchenAt, handle)
	var starts int
	far.Started = func(*avdtp.Endpoint) { starts++ }
	r.event(pair.EventEncryptionChange, []byte{0, handle, 0, 1})
	r.deliver()

	send := r.links.send
	r.links.send = func(uint16, []byte) error { return errors.New("the queue is full") }
	r.play(1)
	r.links.send = send
	if stage := r.links.outputs[handle].source.Stage(); stage != bt.Suspended {
		t.Fatalf("a start that was never sent left the stage %v", stage)
	}

	r.play(5)
	if starts != 1 || !r.links.outputs[handle].playing() {
		t.Errorf("after a lost start: %d starts, playing %v", starts,
			r.links.outputs[handle].playing())
	}
}

func TestASpeakerWithNothingToPlayIsSuspendedAndSoundStartsItAgain(t *testing.T) {
	r := newRig(t)
	r.host.speakers.remember(kitchenAt.String())
	r.host.pairs.Dial(kitchenAt)
	const handle = 0x40
	far := r.connect(kitchenAt, handle)
	var starts, stops int
	far.Started = func(*avdtp.Endpoint) { starts++ }
	far.Stopped = func(*avdtp.Endpoint) { stops++ }
	r.event(pair.EventEncryptionChange, []byte{0, handle, 0, 1})
	r.deliver()
	r.play(1)

	count, _ := frames(t, far)
	r.quiet(1)
	if stops != 1 || r.links.outputs[handle].source.Stage() != bt.Suspended {
		t.Fatalf("with nothing to play: %d stops, stage %v", stops,
			r.links.outputs[handle].source.Stage())
	}
	if len(r.engine().outputs) != 1 {
		t.Error("a suspended speaker left the engine, so sound could never start it again")
	}

	before := *count
	r.play(1)
	r.play(5)
	if starts != 2 || !r.links.outputs[handle].playing() {
		t.Fatalf("sound after the pause: %d starts, playing %v", starts,
			r.links.outputs[handle].playing())
	}
	if *count == before {
		t.Error("nothing reached the speaker after it started again")
	}
}

func TestAMomentWithNoAudioWhilePlayingKeepsTheSpeakerStreaming(t *testing.T) {
	r := newRig(t)
	r.host.speakers.remember(kitchenAt.String())
	r.host.pairs.Dial(kitchenAt)
	const handle = 0x41
	far := r.connect(kitchenAt, handle)
	var stops int
	far.Stopped = func(*avdtp.Endpoint) { stops++ }
	r.event(pair.EventEncryptionChange, []byte{0, handle, 0, 1})
	r.deliver()
	r.play(1)

	r.engine().active = true
	r.quiet(3)
	if stops != 0 || !r.links.outputs[handle].playing() {
		t.Errorf("a dry period while something plays suspended the speaker %d times", stops)
	}

	r.engine().active = false
	r.quiet(1)
	if stops != 1 {
		t.Errorf("with nothing playing the speaker was suspended %d times, want 1", stops)
	}
}

func TestTheSpeakersButtonsReachThePlayerAndItHearsWhatIsPlaying(t *testing.T) {
	r := newRig(t)
	r.host.speakers.remember(kitchenAt.String())
	r.host.pairs.Dial(kitchenAt)
	const handle = 0x42
	far := r.connect(kitchenAt, handle)
	r.event(pair.EventEncryptionChange, []byte{0, handle, 0, 1})
	r.deliver()

	if !far.Controlling() {
		t.Fatal("athena never opened the remote control channel to the speaker")
	}

	press, err := far.Control([]avrcp.Transport{
		{
			Label:   1,
			Type:    avrcp.MessageCommand,
			Payload: avrcp.PassThrough(avrcp.OpPause, avrcp.Pressed).Marshal(),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range press {
		replies, err := r.links.Data(handle, f.Marshal())
		if err != nil {
			t.Fatal(err)
		}
		r.sent[handle] = append(r.sent[handle], replies...)
	}
	r.deliver()
	if p := r.host.options.Player.(*fakePlayer); len(p.did) != 1 || p.did[0] != "pause" {
		t.Errorf("the speaker's pause did %v", p.did)
	}

	register, err := far.Control([]avrcp.Transport{
		{
			Label: 2,
			Type:  avrcp.MessageCommand,
			Payload: avrcp.RegisterNotification(avrcp.EventTrackChanged, 0).
				Frame(avrcp.Notify).
				Marshal(),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range register {
		replies, err := r.links.Data(handle, f.Marshal())
		if err != nil {
			t.Fatal(err)
		}
		r.sent[handle] = append(r.sent[handle], replies...)
	}
	r.deliver()
	before := len(r.sent[handle])
	r.host.Shown(nowplaying.Now{Playing: true, Title: "Misty"})
	r.links.tell()
	if len(r.sent[handle]) == before {
		t.Error("a new track was not told to the speaker that asked")
	}
}

func TestWhatIsPlayingCanChangeWhileALinkEventIsHandled(t *testing.T) {
	r := newRig(t)
	done := make(chan struct{})
	go func() {
		r.links.mu.Lock()
		defer r.links.mu.Unlock()
		r.host.Shown(nowplaying.Now{Playing: true, Title: "Misty"})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("telling speakers what is playing waited on the lock its caller holds")
	}
}

func frames(t *testing.T, far *bt.Sink) (count *int, bitpools map[int]bool) {
	count, bitpools = new(int), map[int]bool{}
	far.Frame = func(f []byte) {
		got, err := sbc.Unpack(f)
		if err != nil {
			t.Errorf("frame %d: %v", *count, err)
			return
		}
		bitpools[got.Header.Bitpool] = true
		*count++
	}
	return count, bitpools
}

var (
	kitchenAt = pair.Addr{9, 8, 7, 6, 5, 4}
	porchAt   = pair.Addr{1, 2, 3, 4, 5, 6}
)

func TestADialedSpeakerIsStartedOnceTheLinkIsEncrypted(t *testing.T) {
	r := newRig(t)
	r.host.speakers.remember(kitchenAt.String())
	r.host.pairs.Dial(kitchenAt)

	const handle = 0x0b
	far := r.connect(kitchenAt, handle)
	var streaming bool
	far.Started = func(*avdtp.Endpoint) { streaming = true }

	if r.links.peers[handle] != nil || r.links.outputs[handle] == nil {
		t.Fatal("the dialed link became a source rather than an output")
	}
	if len(r.sent[handle]) != 0 {
		t.Fatal("data went out before the link was encrypted")
	}

	r.event(pair.EventEncryptionChange, []byte{0, handle, 0, 1})
	r.deliver()

	if streaming {
		t.Fatal("the speaker was started with nothing to play")
	}
	if got := r.host.Outputs(); len(got) != 1 || got[0].Stage != "suspended" || got[0].Playing {
		t.Errorf("a connected speaker with nothing to play reads %+v", got)
	}
	if len(r.engine().outputs) != 1 {
		t.Fatal("a connected speaker is not an output of the engine")
	}

	r.play(1)
	if !streaming {
		t.Fatalf("sound did not start the speaker; outputs %+v", r.host.Outputs())
	}
	if got := r.host.Outputs(); len(got) != 1 || got[0].Stage != "streaming" || !got[0].Playing {
		t.Errorf("a playing speaker reads %+v", got)
	}

	count, _ := frames(t, far)
	r.play(20)
	if want := 960 * 20 / 128; *count != want {
		t.Errorf("the speaker got %d frames, want %d", *count, want)
	}

	r.links.Gone(handle)
	if got := r.host.Outputs(); len(got) != 1 || got[0].Stage != "off" {
		t.Errorf("after the link went, outputs read %+v", got)
	}
	if len(r.engine().outputs) != 0 {
		t.Error("the engine still plays to a speaker that left")
	}
}

func TestARememberedSpeakerThatCallsUsBecomesAnOutput(t *testing.T) {
	r := newRig(t)
	r.host.speakers.remember(kitchenAt.String())

	const handle = 0x0c
	r.connect(kitchenAt, handle)
	if r.links.outputs[handle] == nil || r.links.peers[handle] != nil {
		t.Fatal("a remembered speaker calling in became a source")
	}
	if len(r.sent[handle]) == 0 {
		t.Error("nothing was asked of a speaker that called in")
	}

	r.connect(porchAt, 0x0d)
	if r.links.peers[0x0d] == nil {
		t.Error("an unknown device calling in did not become a source")
	}
}

func TestTwoSpeakersShareTheBitpool(t *testing.T) {
	r := newRig(t)
	for i, at := range []pair.Addr{kitchenAt, porchAt} {
		r.host.speakers.remember(at.String())
		r.host.pairs.Dial(at)
		r.connect(at, uint16(0x10+i))
		r.event(pair.EventEncryptionChange, []byte{0, byte(0x10 + i), 0, 1})
	}
	r.deliver()
	r.play(1)

	var counts []*int
	var pools []map[int]bool
	for _, h := range []uint16{0x10, 0x11} {
		c, p := frames(t, r.far[h])
		counts, pools = append(counts, c), append(pools, p)
	}
	r.play(10)
	for i := range counts {
		if *counts[i] == 0 || !pools[i][sharedBitpool] || len(pools[i]) != 1 {
			t.Errorf("speaker %d got %d frames at bitpools %v", i, *counts[i], pools[i])
		}
	}

	r.links.Gone(0x11)
	c, p := frames(t, r.far[0x10])
	r.play(10)
	if *c == 0 || !p[53] {
		t.Errorf("one speaker left; the other got %d frames at bitpools %v", *c, p)
	}
}

func TestEachSpeakerTellsTheEngineItsOwnDelay(t *testing.T) {
	r := newRig(t)
	for i, at := range []pair.Addr{kitchenAt, porchAt} {
		r.host.speakers.remember(at.String())
		r.host.pairs.Dial(at)
		r.connect(at, uint16(0x20+i))
		r.event(pair.EventEncryptionChange, []byte{0, byte(0x20 + i), 0, 1})
	}
	r.deliver()

	quick, slow := r.links.outputs[0x20], r.links.outputs[0x21]
	quick.source.Endpoint().Delay = 100 * time.Millisecond
	slow.source.Endpoint().Delay = 250 * time.Millisecond
	r.play(2)
	for _, c := range []struct {
		o    *output
		want time.Duration
	}{{quick, 100 * time.Millisecond}, {slow, 250 * time.Millisecond}} {
		if got := c.o.Delay(); got < c.want || got >= c.want+mix.DelayStep {
			t.Errorf("a speaker reporting %v told the engine %v", c.want, got)
		}
	}
}

func TestVolumeChangesDoNotPostponeThePosition(t *testing.T) {
	r := newRig(t)
	media := &level{percent: 40}
	r.host.options.Volume = media
	r.host.options.Player.(*fakePlayer).now = nowplaying.Now{
		Playing: true, Title: "Misty", Elapsed: 30 * time.Second, Length: 3 * time.Minute,
	}
	r.host.speakers.remember(kitchenAt.String())
	r.host.pairs.Dial(kitchenAt)
	const handle = 0x42
	far := r.connect(kitchenAt, handle)
	r.event(pair.EventEncryptionChange, []byte{0, handle, 0, 1})
	r.deliver()

	register, err := far.Control([]avrcp.Transport{{
		Label: 4, Type: avrcp.MessageCommand,
		Payload: avrcp.RegisterNotification(avrcp.EventPosition, 1).Frame(avrcp.Notify).Marshal(),
	}})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range register {
		replies, err := r.links.Data(handle, f.Marshal())
		if err != nil {
			t.Fatal(err)
		}
		r.sent[handle] = append(r.sent[handle], replies...)
	}
	r.deliver()

	due := r.links.positionDue()
	if due.IsZero() {
		t.Fatal("a speaker waiting for the position has none due")
	}
	for i := range 5 {
		media.percent = 41 + i
		r.links.levels()
		r.links.tell()
		r.deliver()
		if got := r.links.positionDue(); !got.Equal(due) {
			t.Fatalf("volume change %d moved the next position from %v to %v", i, due, got)
		}
	}
}

func TestASpeakerListsTheQueueAndPlaysAPick(t *testing.T) {
	r := newRig(t)
	var picked string
	queue := []nowplaying.Track{{Title: "Misty", Artist: "Erroll Garner"}, {Title: "Aja"},
		{Title: "Wonderful"}}
	for i := range queue {
		queue[i].Play = func() { picked = queue[i].Title }
	}
	r.host.options.Player.(*fakePlayer).now = nowplaying.Now{
		Playing: true, Title: "Golden Brown", Queue: queue,
	}
	r.host.speakers.remember(kitchenAt.String())
	r.host.pairs.Dial(kitchenAt)
	const handle = 0x42
	far := r.connect(kitchenAt, handle)
	r.event(pair.EventEncryptionChange, []byte{0, handle, 0, 1})
	r.deliver()

	var answers []avrcp.Browse
	far.Listed = func(b avrcp.Browse) { answers = append(answers, b) }
	from := func(frames []l2cap.Frame, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range frames {
			replies, err := r.links.Data(handle, f.Marshal())
			if err != nil {
				t.Fatal(err)
			}
			r.sent[handle] = append(r.sent[handle], replies...)
		}
		r.deliver()
	}

	from(far.OpenBrowsing())
	if !far.Browsing() {
		t.Fatal("the browsing channel did not open")
	}
	from(far.Browse([]avrcp.Transport{avrcp.TotalItems(avrcp.ScopeNowPlaying).Request(1)}))
	from(far.Browse([]avrcp.Transport{avrcp.FolderItems(avrcp.ScopeNowPlaying, 0, 9).Request(2)}))
	if len(answers) != 2 {
		t.Fatalf("%d browsing answers, want two", len(answers))
	}
	if n, err := avrcp.ParseTotalItems(answers[0].Params); err != nil || n != 3 {
		t.Errorf("the queue counts as %d, %v", n, err)
	}
	items, err := avrcp.ParseFolderItems(answers[1].Params)
	if err != nil || len(items) != 3 {
		t.Fatalf("listed %d items, %v", len(items), err)
	}
	if items[0].Track.Title != "Misty" || items[0].Track.Artist != "Erroll Garner" ||
		items[2].Name != "Wonderful" {
		t.Errorf("listed %+v", items)
	}

	from(far.Control([]avrcp.Transport{
		{
			Label: 3,
			Type:  avrcp.MessageCommand,
			Payload: avrcp.PDU{
				ID: avrcp.PDUPlayItem,
				Params: append(append(
					[]byte{avrcp.ScopeNowPlaying},
					binary.BigEndian.AppendUint64(nil, items[1].UID)...), 0, 0),
			}.Frame(avrcp.Control).
				Marshal(),
		},
	}))
	if picked != "Aja" {
		t.Errorf("picking the second item played %q", picked)
	}
}

func TestEveryQueuedCoverIsListedAndOnlyWhatIsShownIsKept(t *testing.T) {
	r := newRig(t)
	var art bytes.Buffer
	if err := png.Encode(&art, image.NewRGBA(image.Rect(0, 0, 64, 64))); err != nil {
		t.Fatal(err)
	}
	nowOf := func(first int) nowplaying.Now {
		queue := make([]nowplaying.Track, 30)
		for i := range queue {
			queue[i] = nowplaying.Track{Title: fmt.Sprintf("Track %d", i), Art: art.Bytes(),
				ArtID: uint64(first + i)}
		}
		queue[29].Art, queue[29].ArtID = nil, 0
		return nowplaying.Now{Playing: true, Title: "Now", Art: art.Bytes(),
			ArtID: uint64(first - 1), Queue: queue}
	}

	listed := r.host.queueTracks(nowOf(100))
	for i, tr := range listed {
		if (i < 29) != (tr.Art != "") {
			t.Errorf("queue item %d has cover handle %q", i, tr.Art)
		}
	}
	if current, _ := r.host.described(nowOf(100)); current.Art == "" {
		t.Fatal("the current track has no cover handle")
	}

	r.host.queueTracks(nowOf(200))
	r.host.artwork.mu.Lock()
	kept := len(r.host.artwork.byID)
	r.host.artwork.mu.Unlock()
	if kept != 30 {
		t.Errorf("%d covers kept for a playing track and 29 queued covers", kept)
	}
	if _, known := r.host.artwork.image(listed[0].Art); known {
		t.Error("a cover from an old queue was kept")
	}
}

func TestALongQueueIsListedInWhatFitsOnePacket(t *testing.T) {
	r := newRig(t)
	queue := make([]nowplaying.Track, 60)
	for i := range queue {
		queue[i] = nowplaying.Track{Title: fmt.Sprintf("A rather long track title, number %02d", i),
			Artist: "Somebody with a long name"}
	}
	r.host.options.Player.(*fakePlayer).now = nowplaying.Now{
		Playing: true,
		Title:   "Now",
		Queue:   queue,
	}
	r.host.speakers.remember(kitchenAt.String())
	r.host.pairs.Dial(kitchenAt)
	const handle = 0x42
	far := r.connect(kitchenAt, handle)
	r.event(pair.EventEncryptionChange, []byte{0, handle, 0, 1})
	r.deliver()

	var answers []avrcp.Browse
	far.Listed = func(b avrcp.Browse) { answers = append(answers, b) }
	from := func(frames []l2cap.Frame, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range frames {
			replies, err := r.links.Data(handle, f.Marshal())
			if err != nil {
				t.Fatal(err)
			}
			r.sent[handle] = append(r.sent[handle], replies...)
		}
		r.deliver()
	}
	from(far.OpenBrowsing())
	from(far.Browse([]avrcp.Transport{avrcp.FolderItems(avrcp.ScopeNowPlaying, 0, 59).Request(1)}))
	if len(answers) != 1 {
		t.Fatalf("%d answers to one listing", len(answers))
	}
	items, err := avrcp.ParseFolderItems(answers[0].Params)
	if err != nil || len(items) == 0 || len(items) >= 60 {
		t.Fatalf("listed %d of 60 in one packet, %v", len(items), err)
	}
	if items[0].Name != queue[0].Title {
		t.Errorf("the first item is %q", items[0].Name)
	}
}

func TestASpeakerFetchesTheCoverArtOfWhatIsPlaying(t *testing.T) {
	r := newRig(t)
	var art bytes.Buffer
	if err := png.Encode(&art, image.NewRGBA(image.Rect(0, 0, 640, 480))); err != nil {
		t.Fatal(err)
	}
	r.host.options.Player.(*fakePlayer).now = nowplaying.Now{
		Playing: true, Title: "Misty", Art: art.Bytes(), ArtID: 7,
	}
	r.host.speakers.remember(kitchenAt.String())
	r.host.pairs.Dial(kitchenAt)
	const handle = 0x42
	far := r.connect(kitchenAt, handle)
	r.event(pair.EventEncryptionChange, []byte{0, handle, 0, 1})
	r.deliver()

	var heard [][]byte
	far.Image = func(p []byte) { heard = append(heard, slices.Clone(p)) }
	ask := func(frames []l2cap.Frame, err error) []byte {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		before := len(heard)
		for _, f := range frames {
			replies, err := r.links.Data(handle, f.Marshal())
			if err != nil {
				t.Fatal(err)
			}
			r.sent[handle] = append(r.sent[handle], replies...)
		}
		r.deliver()
		if len(heard) == before {
			return nil
		}
		return heard[len(heard)-1]
	}

	ask(far.OpenArt(bt.ArtPSM))
	if !far.Imaging() {
		t.Fatal("the cover art channel did not open")
	}
	hello, err := obex.ParseAnswer(
		ask(far.Art(obex.Connect(0x0200, obex.CoverArtTarget).Marshal())),
		true,
	)
	if err != nil || hello.Code != obex.OK {
		t.Fatalf("connecting to cover art answered %#x, %v", hello.Code, err)
	}
	session, _ := hello.Connection()

	ask(far.Attributes(avrcp.AttrTitle, avrcp.AttrCoverArt))
	picture := far.Remote().State().Track.Art
	if len(picture) != 7 {
		t.Fatalf("the track's image handle is %q", picture)
	}

	made := make(chan struct{}, 1)
	r.host.artwork.made = func() { made <- struct{}{} }
	var body []byte
	if early := ask(far.Art(obex.Thumbnail(session, picture).Marshal())); early != nil {
		t.Fatal("the thumbnail was answered before it was made")
	}
	select {
	case <-made:
	case <-time.After(5 * time.Second):
		t.Fatal("the thumbnail was never made")
	}
	before := len(heard)
	r.links.images()
	r.deliver()
	if len(heard) == before {
		t.Fatal("the waiting request was not answered once the thumbnail was made")
	}
	packet := heard[len(heard)-1]
	for range 200 {
		p, err := obex.ParseAnswer(packet, false)
		if err != nil {
			t.Fatal(err)
		}
		chunk, done := p.Body()
		body = append(body, chunk...)
		if done {
			break
		}
		if p.Code != obex.Continue {
			t.Fatalf("a thumbnail part answered %#x", p.Code)
		}
		packet = ask(far.Art(obex.More(session).Marshal()))
	}
	got, err := jpeg.DecodeConfig(bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if got.Width != obex.ThumbnailSide || got.Height != obex.ThumbnailSide {
		t.Errorf("the thumbnail is %dx%d", got.Width, got.Height)
	}
}

func TestASpeakerWithAbsoluteVolumeFollowsMedia(t *testing.T) {
	r := newRig(t)
	media := &level{percent: 40}
	r.host.options.Volume = media
	r.host.speakers.remember(kitchenAt.String())
	r.host.speakers.find(kitchenAt.String()).Trim = -6
	r.host.pairs.Dial(kitchenAt)
	const handle = 0x42
	far := r.connect(kitchenAt, handle)
	r.event(pair.EventEncryptionChange, []byte{0, handle, 0, 1})
	r.deliver()

	o := r.links.outputs[handle]
	if !o.source.Absolute() {
		t.Fatal("a speaker offering volume changes was not driven by absolute volume")
	}
	if got := far.Remote().State().Volume; got != 40 {
		t.Errorf("the speaker was set to %d%%, want media 40%%", got)
	}

	media.percent = 70
	r.links.levels()
	r.deliver()
	if got := far.Remote().State().Volume; got != 70 {
		t.Errorf("media 70%% reached the speaker as %d%%", got)
	}

	out := make([]int16, 4)
	o.Render([]mix.Part{
		{Stream: schema.StreamMedia, Samples: []int16{8000, -8000, 0, 0}, Level: volume.Gain(70)},
		{Stream: schema.StreamAlerts, Samples: []int16{0, 0, 4000, -4000}, Level: volume.Gain(70)},
	}, out)
	if want := int16(8000 * trimGain(-6)); out[0] < want-1 || out[0] > want+1 {
		t.Errorf("music on the speaker is %d, want %d at full level", out[0], want)
	}
	if want := int16(4000 * trimGain(-6)); out[2] < want-1 || out[2] > want+1 {
		t.Errorf("an alert as loud as the music is %d, want %d", out[2], want)
	}
}

func TestTurningTheSpeakerSetsMediaOutsideTheLock(t *testing.T) {
	r := newRig(t)
	media := &level{percent: 40}
	r.host.options.Volume = media
	r.host.speakers.remember(kitchenAt.String())
	r.host.pairs.Dial(kitchenAt)
	const handle = 0x42
	far := r.connect(kitchenAt, handle)
	r.event(pair.EventEncryptionChange, []byte{0, handle, 0, 1})
	r.deliver()

	for _, asked := range []int{25, 100} {
		frames, err := far.Control(far.Remote().Volumed(asked))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range frames {
			replies, err := r.links.Data(handle, f.Marshal())
			if err != nil {
				t.Fatal(err)
			}
			r.sent[handle] = append(r.sent[handle], replies...)
		}
		r.deliver()
		if media.percent == asked {
			t.Errorf("media was set to %d%% while the link was still being handled", asked)
		}
		r.links.turned()
		if media.percent != asked {
			t.Errorf("turning the speaker to %d%% left media %d%%", asked, media.percent)
		}
	}
}

func TestMediaOnlyLeavesEverythingElseOffTheSpeaker(t *testing.T) {
	r := newRig(t)
	o := &output{links: r.links, address: kitchenAt, source: bt.NewSource()}
	parts := []mix.Part{
		{Stream: schema.StreamMedia, Samples: []int16{8000, 0}, Level: 1},
		{Stream: schema.StreamAlerts, Samples: []int16{0, 8000}, Level: 1},
	}

	out := make([]int16, 2)
	o.Render(parts, out)
	if out[0] == 0 || out[1] == 0 || !o.Carries(schema.StreamAlerts) {
		t.Fatalf("with media only off the speaker got %v", out)
	}

	if err := r.host.SetMediaOnly(true); err != nil {
		t.Fatal(err)
	}
	o.Render(parts, out)
	if out[0] == 0 || out[1] != 0 {
		t.Errorf("with media only on the speaker got %v, want music and no alert", out)
	}
	if o.Carries(schema.StreamAlerts) || !o.Carries(schema.StreamMedia) {
		t.Error("the speaker says it carries alerts, or not media, with media only on")
	}
}

func TestOnlyTheSpeakerLevelScalesWhatASpeakerWithoutAbsoluteVolumeGets(t *testing.T) {
	r := newRig(t)
	r.host.speakers.remember(kitchenAt.String())
	r.host.speakers.find(kitchenAt.String()).Trim = -6
	o := &output{links: r.links, address: kitchenAt, source: bt.NewSource()}

	out := make([]int16, 4)
	o.Render([]mix.Part{{Samples: []int16{8000, 8000, -8000, -8000}, Level: 1}}, out)
	want := int16(8000 * trimGain(-6))
	for i, v := range out {
		if diff := int(v) - int(want)*[]int{1, 1, -1, -1}[i]; diff < -1 || diff > 1 {
			t.Errorf("sample %d is %d, want %d at -6 dB", i, v, want)
		}
	}
}

func TestOurQueuedAudioCountsTowardTheDelay(t *testing.T) {
	h := sbc.Header{Rate: 48000, Blocks: 16, Mode: sbc.JointStereo, Subbands: 8, Bitpool: 53}
	enc, err := sbc.NewEncoder(h)
	if err != nil {
		t.Fatal(err)
	}
	o := &output{source: bt.NewSource(), encoder: enc}
	o.source.Endpoint().Delay = 150 * time.Millisecond
	o.pcm = make([]int16, 64*2)
	o.frames = make([][]byte, 3)
	o.packetBytes, o.packetSamples = 660, 5*128

	held := func(uint16) (int, int) { return 4, 339 }
	for range 400 {
		o.measure(held)
	}
	want := 64 + 3*128 + 4*5*128/2
	if got := int(o.backlog + 0.5); got != want {
		t.Errorf("backlog %d frames, want %d", got, want)
	}
	total := 150*time.Millisecond + time.Duration(want)*time.Second/48000
	if got := o.delay(); got < total-time.Millisecond || got > total+time.Millisecond {
		t.Errorf("delay %v, want the report plus what we hold, %v", got, total)
	}
	if o.reported() != 150*time.Millisecond {
		t.Errorf("the speaker's own report reads %v", o.reported())
	}
}

func TestAPhonePlayingInHearsOurDelay(t *testing.T) {
	r := newRig(t)
	r.host.options.Queue.(*fakeQueue).latency = 120 * time.Millisecond

	phoneAt := pair.Addr{7, 7, 7, 7, 7, 7}
	const handle = 0x30
	params := binary.LittleEndian.AppendUint16([]byte{0}, handle)
	params = append(params, phoneAt[:]...)
	r.event(pair.EventConnectionComplete, append(params, pair.LinkACL, 0))
	if r.links.peers[handle] == nil {
		t.Fatal("the phone did not become a source")
	}

	phone := bt.NewSource()
	var told time.Duration
	phone.Delayed = func(e *avdtp.Endpoint) { told = e.Delay }
	exchange := func(queue []l2cap.Frame) {
		for steps := 0; len(queue) > 0; steps++ {
			if steps > 200 {
				t.Fatal("the link never went quiet")
			}
			f := queue[0]
			queue = queue[1:]
			replies, err := r.links.Data(handle, f.Marshal())
			if err != nil {
				t.Fatal(err)
			}
			for _, pdu := range replies {
				back, err := l2cap.ParseFrame(pdu)
				if err != nil {
					t.Fatal(err)
				}
				more, err := phone.Receive(back)
				if err != nil {
					t.Fatal(err)
				}
				queue = append(queue, more...)
			}
		}
	}
	opening, err := phone.Begin()
	if err != nil {
		t.Fatal(err)
	}
	exchange(opening)
	start, err := phone.Resume()
	if err != nil {
		t.Fatal(err)
	}
	exchange(start)

	if phone.Stage() != bt.Streaming {
		t.Fatalf("the phone stopped at %v", phone.Stage())
	}
	if told != 120*time.Millisecond {
		t.Errorf("the phone heard a delay of %v, want the output's 120ms", told)
	}
}

func TestTheLevelQuietensOnlyThatSpeaker(t *testing.T) {
	if g := trimGain(-6); g < 0.49 || g > 0.51 {
		t.Errorf("-6 dB is a gain of %v", g)
	}
	if trimGain(0) != 1 {
		t.Error("0 dB changes the level")
	}
}

func TestSpeakersAreRememberedAcrossARestart(t *testing.T) {
	r := newRig(t)
	r.host.links = nil
	if err := r.host.Connect(kitchenAt.String()); err != nil {
		t.Fatal(err)
	}
	if err := r.host.SetTrim(kitchenAt.String(), -6); err != nil {
		t.Fatal(err)
	}
	if err := r.host.SetAutoconnect(kitchenAt.String(), false); err != nil {
		t.Fatal(err)
	}
	if err := r.host.SetInRoom(kitchenAt.String(), true); err != nil {
		t.Fatal(err)
	}
	r.host.rename(kitchenAt.String(), "Kitchen")

	back := loadSpeakers(r.host.speakers.path)
	if len(back.List) != 1 {
		t.Fatalf("read back %+v", back)
	}
	if sp := back.List[0]; sp.Name != "Kitchen" || sp.Trim != -6 || sp.Autoconnect || !sp.InRoom {
		t.Errorf("read back %+v", sp)
	}

	if err := r.host.Forget(kitchenAt.String()); err != nil {
		t.Fatal(err)
	}
	if back := loadSpeakers(r.host.speakers.path); len(back.List) != 0 {
		t.Errorf("a forgotten speaker came back: %+v", back.List)
	}
}

func TestTheAdjustmentAddsToTheReportedDelay(t *testing.T) {
	r := newRig(t)
	r.host.speakers.remember(kitchenAt.String())
	o := &output{links: r.links, address: kitchenAt, source: bt.NewSource()}
	o.source.Endpoint().Delay = 100 * time.Millisecond

	if err := r.host.SetOffset(kitchenAt.String(), 40); err != nil {
		t.Fatal(err)
	}
	if got := o.Delay(); got != 140*time.Millisecond {
		t.Errorf("delay %v, want the reported 100ms plus 40ms", got)
	}
	if err := r.host.SetOffset(kitchenAt.String(), -500); err != nil {
		t.Fatal(err)
	}
	if got := o.Delay(); got != 0 {
		t.Errorf("an adjustment below the report gave %v, want 0", got)
	}
	if back := loadSpeakers(r.host.speakers.path); back.List[0].Offset != -200 {
		t.Errorf("saved %d ms, want the longest -200", back.List[0].Offset)
	}
}

func TestASpeakerInThisRoomSaysSoToTheEngine(t *testing.T) {
	r := newRig(t)
	r.host.speakers.remember(kitchenAt.String())
	o := &output{links: r.links, address: kitchenAt}
	if o.InRoom() {
		t.Error("a speaker nobody placed reads as in this room")
	}
	if err := r.host.SetInRoom(kitchenAt.String(), true); err != nil {
		t.Fatal(err)
	}
	if !o.InRoom() {
		t.Error("a speaker placed in this room does not say so")
	}
}

func TestAlsoPlayingHereKeepsTheBoard(t *testing.T) {
	r := newRig(t)
	if r.engine().local {
		t.Error("a speaker playing alone leaves the board on")
	}
	if err := r.host.SetAlsoHere(true); err != nil {
		t.Fatal(err)
	}
	if !r.engine().local {
		t.Error("also playing here left the board off")
	}
}

func TestConnectAutomaticallyLeavesARunningLinkAlone(t *testing.T) {
	r := newRig(t)
	r.host.speakers.remember(kitchenAt.String())
	if err := r.host.SetAutoconnect(kitchenAt.String(), true); err != nil {
		t.Fatal(err)
	}
	select {
	case <-r.host.wake:
		t.Fatal("turning connect automatically on restarted Bluetooth under a live link")
	default:
	}

	r.host.links = nil
	if err := r.host.SetAutoconnect(kitchenAt.String(), true); err != nil {
		t.Fatal(err)
	}
	select {
	case <-r.host.wake:
	default:
		t.Error("with Bluetooth not running, connect automatically did not start it")
	}
}

func TestClosingHandsBackEveryLinkToDrop(t *testing.T) {
	r := newRig(t)
	r.host.speakers.remember(kitchenAt.String())
	r.connect(kitchenAt, 0x50)
	r.connect(porchAt, 0x51)
	got := r.links.close()
	slices.Sort(got)
	if len(got) != 2 || got[0] != 0x50 || got[1] != 0x51 {
		t.Errorf("closing would disconnect %v, want the speaker and the phone", got)
	}
}

func TestOnlyAutoconnectSpeakersAreRedialed(t *testing.T) {
	r := newRig(t)
	for _, at := range []pair.Addr{kitchenAt, porchAt} {
		r.host.speakers.remember(at.String())
	}
	r.host.speakers.find(porchAt.String()).Autoconnect = false
	if got := r.host.wanted(); len(got) != 1 || got[0] != kitchenAt {
		t.Errorf("wanted %v", got)
	}
	r.host.parked[kitchenAt.String()] = true
	if got := r.host.wanted(); len(got) != 0 {
		t.Errorf("a disconnected speaker is still wanted: %v", got)
	}
}
