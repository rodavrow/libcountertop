package castgroups

import (
	"bytes"
	"context"
	"encoding/json"
	"net/netip"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/audio/timed"
	"github.com/ygelfand/libcountertop/pkg/media/nowplaying"
)

type session struct {
	mu                           sync.Mutex
	began, ended, released, seen int
}

func (s *session) Began(nowplaying.Source)   { s.mu.Lock(); s.began++; s.mu.Unlock() }
func (s *session) Ended(nowplaying.Source)   { s.mu.Lock(); s.ended++; s.mu.Unlock() }
func (s *session) Release(nowplaying.Source) { s.mu.Lock(); s.released++; s.mu.Unlock() }
func (s *session) Changed()                  { s.mu.Lock(); s.seen++; s.mu.Unlock() }

const statusPlaying = `{"type":"MEDIA_STATUS","status":[{"currentTime":80.5,` +
	`"playerState":"PLAYING","media":{"duration":259.1,"metadata":` +
	`{"title":"Song","artist":"Band","albumName":"Record"}}}]}`

func TestTheLeadersUnlaunchEndsTheCardAfterAStopHere(t *testing.T) {
	s := &session{}
	m := NewMember(testGroup, time.Now(), Config{
		Output:      timed.NewOutput("cast group", outSink{time.Now()}),
		Arbitration: &turns{},
		Media:       s,
	})
	m.open()
	m.playing = true
	m.heard(statusPlaying)
	m.Stop()

	c, err := ParseControl([]byte{0x1a, 0x02, 0x18, 0x00})
	if err != nil || c.Unlaunch == nil {
		t.Fatalf("unlaunch %+v %v", c.Unlaunch, err)
	}
	m.handle(c, &link{})
	if s.ended != 1 || s.released != 1 {
		t.Errorf("ended %d released %d, want 1 each", s.ended, s.released)
	}
	if n := m.Now(); n.Title != "" || n.Can != 0 {
		t.Errorf("card after unlaunch %+v", n)
	}
}

func TestMediaStatusFillsTheCard(t *testing.T) {
	m := NewMember(testGroup, time.Now(), Config{})
	m.name = "kitchen"
	m.playing = true
	m.heard(statusPlaying)

	n := m.Now()
	if n.Title != "Song" || n.Artist != "Band" || n.Album != "Record" {
		t.Errorf("now %+v", n)
	}
	if !n.Playing || n.Paused {
		t.Errorf("playing %v paused %v", n.Playing, n.Paused)
	}
	if n.Length != 259100*time.Millisecond || n.Elapsed < 80500*time.Millisecond {
		t.Errorf("length %v elapsed %v", n.Length, n.Elapsed)
	}
	if n.Can != 0 {
		t.Errorf("controls %v offered", n.Can)
	}
	if m.Label() != "kitchen" || m.Kind() != nowplaying.FromCast {
		t.Errorf("label %q kind %v", m.Label(), m.Kind())
	}

	m.heard(`{"type":"MEDIA_STATUS","status":[{"currentTime":81,"playerState":"PAUSED"}]}`)
	n = m.Now()
	if !n.Paused || n.Playing || n.Title != "Song" || n.Elapsed != 81*time.Second {
		t.Errorf("after pause %+v", n)
	}
}

func TestCardButtonsFollowTheAppAndReachTheLeader(t *testing.T) {
	m := NewMember(testGroup, time.Now(), Config{
		Output:      timed.NewOutput("cast group", outSink{time.Now()}),
		Arbitration: &turns{},
	})
	m.playing = true
	var sent bytes.Buffer
	m.conn = &sent

	if n := m.Now(); n.Can != 0 {
		t.Errorf("buttons %v before any status", n.Can)
	}
	m.heard(`{"type":"MEDIA_STATUS","status":[{"mediaSessionId":77,` +
		`"supportedMediaCommands":65,"playerState":"PLAYING"}]}`)
	can := m.Now().Can
	if !can.Has(nowplaying.CanPause) || !can.Has(nowplaying.CanNext) ||
		!can.Has(nowplaying.CanStop) || can.Has(nowplaying.CanPrevious) {
		t.Errorf("buttons %v for commands 65", can)
	}

	m.Pause()
	body, err := ReadFrame(&sent)
	if err != nil {
		t.Fatal(err)
	}
	c, err := ParseControl(body)
	if err != nil || len(c.Media) != 1 {
		t.Fatalf("sent %x %v", body, err)
	}
	var cmd struct {
		Type    string `json:"type"`
		Session int64  `json:"mediaSessionId"`
	}
	if err := json.Unmarshal([]byte(c.Media[0]), &cmd); err != nil ||
		cmd.Type != "PAUSE" || cmd.Session != 77 {
		t.Errorf("command %q %v", c.Media[0], err)
	}

	m.Previous()
	body, err = ReadFrame(&sent)
	if err != nil {
		t.Fatal(err)
	}
	c, err = ParseControl(body)
	if err != nil || len(c.Media) != 1 {
		t.Fatalf("sent %x %v", body, err)
	}
	var skip struct {
		Type string `json:"type"`
		Jump int    `json:"jump"`
	}
	if err := json.Unmarshal([]byte(c.Media[0]), &skip); err != nil ||
		skip.Type != "QUEUE_UPDATE" || skip.Jump != -1 {
		t.Errorf("previous %q %v", c.Media[0], err)
	}

	m.Stop()
	body, err = ReadFrame(&sent)
	if err != nil {
		t.Fatal(err)
	}
	unlaunch := append([]byte{0x1a, byte(2 + len(testGroup)), 0x0a, byte(len(testGroup))},
		testGroup...)
	if !bytes.Equal(body, unlaunch) {
		t.Errorf("stop sent %x, want unlaunch %x", body, unlaunch)
	}
}

func TestTheGroupSliderSetsTheDeviceVolume(t *testing.T) {
	var level float32
	var muted bool
	m := NewMember(testGroup, time.Now(), Config{
		Volume: func(l float32, mu bool) { level, muted = l, mu },
	})
	m.handle(Control{Volume: &Volume{Level: 0.33, Muted: true}}, &link{clock: NewSync(time.Now())})
	if level != 0.33 || !muted {
		t.Errorf("level %v muted %v", level, muted)
	}
}

func TestAStreamOpensAndClosesTheSession(t *testing.T) {
	media := &session{}
	m := NewMember(testGroup, time.Now(), Config{
		Output:      timed.NewOutput("cast group", outSink{time.Now()}),
		Arbitration: &turns{},
		Media:       media,
	})
	m.started(Start{Stream: 2, Key: keyA, Origin: time.Second}, NewSync(time.Now()))
	m.started(Start{Stream: 3, Key: keyA, Origin: time.Second}, NewSync(time.Now()))
	m.left()
	media.mu.Lock()
	defer media.mu.Unlock()
	if media.began != 1 || media.ended != 1 || media.released != 1 {
		t.Errorf("began %d ended %d released %d", media.began, media.ended, media.released)
	}
}

func TestAnotherSourceQuietsTheGroup(t *testing.T) {
	arb := &turns{}
	m := NewMember(testGroup, time.Now(), Config{
		Output:      timed.NewOutput("cast group", outSink{time.Now()}),
		Arbitration: arb,
	})
	m.started(Start{Stream: 2, Key: keyA, Origin: time.Second}, NewSync(time.Now()))
	m.Stop()
	if err := m.Packet(sealFrame(t, keyA, 2, 0, 1, 0, []byte{0xfc}), time.Now()); err == nil {
		t.Error("audio played after stopping")
	}
	if took, gave := arb.counts(); took != 1 || gave != 1 {
		t.Errorf("took %d gave %d", took, gave)
	}
}

func TestResumeBringsAStoppedGroupBack(t *testing.T) {
	arb := &turns{}
	media := &session{}
	out := timed.NewOutput("cast group", outSink{time.Now()})
	m := NewMember(testGroup, time.Now().Add(-time.Hour), Config{
		Output:      out,
		Arbitration: arb,
		Media:       media,
	})
	l := &link{clock: NewSync(time.Now())}
	m.handle(Control{Start: &Start{Stream: 2, Key: keyA, Origin: time.Hour - 10*time.Second}}, l)
	m.handle(Control{Pause: &Pause{}}, l)
	m.Stop()
	m.handle(Control{Resume: &Resume{First: 4}}, l)

	playAt := uint32(11 * time.Second / time.Microsecond)
	if err := m.Packet(
		sealFrame(t, keyA, 2, 0, 1, playAt, []byte{0xfc, 0xff, 0xfe}),
		time.Now(),
	); err != nil {
		t.Fatalf("audio after resume: %v", err)
	}
	if took, gave := arb.counts(); took != 2 || gave != 1 {
		t.Errorf("took %d gave %d", took, gave)
	}
	media.mu.Lock()
	defer media.mu.Unlock()
	if media.began != 2 {
		t.Errorf("began %d, want the card back", media.began)
	}
}

func TestTimeSyncRunsOnlyWhileAStreamPlays(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	l := &link{ctx: ctx, at: netip.MustParseAddrPort("127.0.0.1:9"), clock: NewSync(time.Now())}
	l.syncing()
	first := l.cancel
	l.syncing()
	if first == nil || reflect.ValueOf(first).Pointer() != reflect.ValueOf(l.cancel).Pointer() {
		t.Error("a second start began another sync")
	}
	l.idle()
	if l.cancel != nil {
		t.Error("sync still running after the stream paused")
	}
}
