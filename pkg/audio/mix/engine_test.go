package mix

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type fakeOutput struct {
	delay   time.Duration
	written [][]int16
	played  []int16
	room    []int16
	inRoom  bool
}

func (f *fakeOutput) InRoom() bool { return f.inRoom }

type jittery struct {
	fakeOutput
	readings []time.Duration
	read     int
}

func (j *jittery) Delay() time.Duration {
	j.read++
	return j.readings[j.read%len(j.readings)]
}

func TestAJitteringDelayLeavesTheHoldsAlone(t *testing.T) {
	board := &jittery{readings: []time.Duration{150 * time.Millisecond, 162 * time.Millisecond}}
	speaker := &fakeOutput{delay: 100 * time.Millisecond}
	e := engine(&board.fakeOutput)
	e.board.out = board
	e.Add(speaker)
	run(t, e, 1)
	first := e.others[0].hold.Len()
	for range 200 {
		run(t, e, 1)
		if got := e.others[0].hold.Len(); got != first {
			t.Fatalf("the speaker's hold moved from %d to %d on jitter alone", first, got)
		}
	}
}

func TestABoardSlowerThanTheLagIsLeftUnheld(t *testing.T) {
	board := &fakeOutput{delay: 67 * time.Millisecond}
	speaker := &fakeOutput{delay: 19 * time.Millisecond}
	e := engine(board)
	e.Add(speaker)
	e.SetLocal(false)

	var logged bytes.Buffer
	was := slog.Default()
	slog.SetDefault(
		slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug})),
	)
	t.Cleanup(func() { slog.SetDefault(was) })

	run(t, e, 50)
	if e.board.held != 0 || e.board.hold.Len() != 0 {
		t.Errorf("the board is held %v with nothing to wait for", e.board.held)
	}
	if n := strings.Count(logged.String(), "audio hold"); n != 0 {
		t.Errorf("a hold that never moved was logged %d times", n)
	}
}

func TestARealChangeInDelayMovesTheHold(t *testing.T) {
	board := &fakeOutput{delay: 20 * time.Millisecond}
	speaker := &fakeOutput{delay: 100 * time.Millisecond}
	e := engine(board)
	e.Add(speaker)
	run(t, e, 1)
	if e.board.held != 80*time.Millisecond {
		t.Fatalf("the board is held %v, want 80ms", e.board.held)
	}
	speaker.delay = 200 * time.Millisecond
	run(t, e, 500)
	if e.board.held < 170*time.Millisecond {
		t.Errorf("after the speaker's delay rose to 200ms the board is held %v", e.board.held)
	}
}

func (f *fakeOutput) Render(parts []Part, out []int16) {
	sum := make([]int32, len(out))
	for _, p := range parts {
		add(sum, p.Samples, p.Level)
	}
	for i, v := range sum {
		out[i] = Clamp(v)
	}
}

func (f *fakeOutput) Write(_ context.Context, out []int16) error {
	f.written = append(f.written, append([]int16(nil), out...))
	return nil
}

func (f *fakeOutput) Delay() time.Duration { return f.delay }

func (f *fakeOutput) Played(out, room []int16, _ uint64) {
	f.played = append(f.played, out...)
	f.room = append(f.room, room...)
}

const testRate = 1000

func engine(board *fakeOutput) *Engine {
	return NewEngine(Format{Rate: testRate, Channels: 1, Period: 10}, board)
}

func run(t *testing.T, e *Engine, periods int) {
	t.Helper()
	for range periods {
		if err := e.period(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
}

func flat(chunks [][]int16) []int16 {
	var out []int16
	for _, c := range chunks {
		out = append(out, c...)
	}
	return out
}

func counting(n int) []int16 {
	out := make([]int16, n)
	for i := range out {
		out[i] = int16(i + 1)
	}
	return out
}

func firstSound(s []int16) int {
	for i, v := range s {
		if v != 0 {
			return i
		}
	}
	return -1
}

func TestOutputsWithDifferentDelaysSoundTogether(t *testing.T) {
	board := &fakeOutput{delay: 20 * time.Millisecond}
	speaker := &fakeOutput{delay: 80 * time.Millisecond}
	e := engine(board)
	e.Add(speaker)
	e.Lane(schema.StreamMedia).Play(counting(100))
	run(t, e, 12)

	b, s := flat(board.written), flat(speaker.written)
	if firstSound(s) != 0 {
		t.Errorf("the slow speaker was held back %d samples", firstSound(s))
	}
	if got := firstSound(b); got != 60 {
		t.Errorf("the board was held back %d samples, want the 60 ms difference", got)
	}
	if e.Latency() != 80*time.Millisecond {
		t.Errorf("latency %v, want the slowest output's", e.Latency())
	}
}

func TestBoardSilentWhenNotPlayingHere(t *testing.T) {
	board := &fakeOutput{delay: 20 * time.Millisecond}
	speaker := &fakeOutput{delay: 80 * time.Millisecond}
	e := engine(board)
	e.Add(speaker)
	e.SetLocal(false)
	e.Lane(schema.StreamMedia).Play(counting(50))
	run(t, e, 5)

	if firstSound(flat(board.written)) != -1 {
		t.Error("the board played while it was not wanted")
	}
	if firstSound(flat(speaker.written)) != 0 {
		t.Error("the speaker did not play")
	}
	if len(board.written) != 5 {
		t.Errorf("the board wrote %d periods, it still paces the engine", len(board.written))
	}
}

type mediaOnly struct{ fakeOutput }

func (*mediaOnly) Carries(s schema.Stream) bool { return s == schema.StreamMedia }

func TestWhatNoSpeakerCarriesStillPlaysHere(t *testing.T) {
	board := &fakeOutput{delay: 20 * time.Millisecond}
	speaker := &mediaOnly{fakeOutput{delay: 20 * time.Millisecond}}
	e := engine(board)
	e.Add(speaker)
	e.SetLocal(false)
	e.Lane(schema.StreamMedia).Play(counting(50))
	run(t, e, 5)
	if firstSound(flat(board.written)) != -1 {
		t.Error("the board played media the speaker carries while not playing here")
	}

	e.Lane(schema.StreamAlerts).Play(counting(50))
	run(t, e, 5)
	if firstSound(flat(board.written)) == -1 {
		t.Error("an alert the speaker does not carry was heard nowhere")
	}
	if !e.Feeding() {
		t.Error("the board was playing an alert but did not say it was feeding")
	}
}

func TestBoardAloneHasNoHold(t *testing.T) {
	board := &fakeOutput{delay: 40 * time.Millisecond}
	e := engine(board)
	e.SetLocal(false)
	e.Lane(schema.StreamMedia).Play(counting(20))
	run(t, e, 2)
	if firstSound(flat(board.written)) != 0 {
		t.Error("with no other output the board must play")
	}
}

func TestTheClockMapsFramesToTimes(t *testing.T) {
	board := &fakeOutput{delay: 50 * time.Millisecond}
	e := engine(board)
	if !e.When(0).IsZero() && e.FrameAt(time.Now()) != 0 {
		t.Error("an engine that has written nothing knows a frame")
	}
	run(t, e, 3)
	if e.Written() != 30 {
		t.Fatalf("written %d", e.Written())
	}
	at := e.When(30)
	if back := e.FrameAt(at); back < 29 || back > 31 {
		t.Errorf("frame 30 heard at %v maps back to %d", at, back)
	}
	if d := e.When(40).Sub(e.When(30)); d != 10*time.Millisecond {
		t.Errorf("10 frames apart are %v apart", d)
	}
}

func TestALaneKnowsWhatHasBeenHeard(t *testing.T) {
	board := &fakeOutput{}
	e := engine(board)
	lane := e.Lane(schema.StreamMedia)
	lane.Play(counting(100))
	run(t, e, 4)
	time.Sleep(5 * time.Millisecond)
	got := lane.Heard()
	if got < 30 || got > 40 {
		t.Errorf("heard %d samples after 40 were written with no delay", got)
	}
	if lane.Queued() != 60 {
		t.Errorf("queued %d", lane.Queued())
	}
	if lead := lane.Lead(); lead != 60*time.Millisecond {
		t.Errorf("lead %v, want the 60 queued samples", lead)
	}
}

func TestDuckingLowersMedia(t *testing.T) {
	board := &fakeOutput{}
	e := engine(board)
	e.DuckDB = func() float64 { return -20 }
	full := make([]int16, 100)
	for i := range full {
		full[i] = 1000
	}
	e.Lane(schema.StreamMedia).Play(full)
	e.DuckMedia(true)
	run(t, e, 10)
	if got := flat(board.written)[90]; got != 100 {
		t.Errorf("ducked by 20 dB, 1000 came out as %d", got)
	}
}

func TestDuckingRampsInsteadOfStepping(t *testing.T) {
	board := &fakeOutput{}
	e := engine(board)
	e.DuckDB = func() float64 { return -20 }
	full := make([]int16, 100)
	for i := range full {
		full[i] = 1000
	}
	e.Lane(schema.StreamMedia).Play(full)
	e.DuckMedia(true)
	run(t, e, 10)
	got := flat(board.written)
	if got[0] < 950 {
		t.Errorf("the first sample dropped to %d at once", got[0])
	}
	if got[59] > 110 || got[59] < 90 {
		t.Errorf("after the 60 ms ramp the level is %d, want 100", got[59])
	}
	for i := 1; i < 60; i++ {
		if got[i] > got[i-1] {
			t.Fatalf("the duck went back up at %d: %d then %d", i, got[i-1], got[i])
		}
	}
}

type tapped struct{ got []int16 }

func (t *tapped) Offer(mix []int16) { t.got = append(t.got, mix...) }

func TestTheTapHearsTheMixWhenItIsHeard(t *testing.T) {
	board := &fakeOutput{delay: 30 * time.Millisecond}
	e := engine(board)
	tap := &tapped{}
	e.SetTap(tap)
	e.Lane(schema.StreamMedia).Play(counting(20))
	run(t, e, 1)
	run(t, e, 4)
	if got := firstSound(tap.got); got != 30 {
		t.Errorf("the tap heard the mix %d samples in, want the 30 ms latency", got)
	}
}

func TestPlayedSeesWhatIsWritten(t *testing.T) {
	board := &fakeOutput{}
	e := engine(board)
	e.Lane(schema.StreamMedia).Play(counting(10))
	run(t, e, 1)
	if len(board.played) != 10 || board.played[9] != 10 {
		t.Errorf("played %v", board.played)
	}
}

func TestTheBoardHearsWhatSpeakersInTheRoomPlayAlongsideIt(t *testing.T) {
	board := &fakeOutput{delay: 20 * time.Millisecond}
	near := &fakeOutput{delay: 80 * time.Millisecond, inRoom: true}
	far := &fakeOutput{delay: 80 * time.Millisecond}
	e := engine(board)
	e.Add(near)
	e.Add(far)
	e.SetLocal(false)
	e.Lane(schema.StreamMedia).Play(counting(10))
	run(t, e, 12)

	if got := firstSound(board.played); got != -1 {
		t.Errorf("the board played at %d while not playing here", got)
	}
	if got, want := firstSound(board.room), firstSound(flat(near.written))+60; got != want {
		t.Errorf(
			"the room reference starts at %d, want %d: the speaker sounds 60 ms after the board",
			got,
			want,
		)
	}
	if board.room[firstSound(board.room)] != 1 {
		t.Errorf("the room reference has %v, want only the speaker in the room", board.room)
	}
}

func TestNoSpeakerNoRoom(t *testing.T) {
	board := &fakeOutput{}
	e := engine(board)
	e.Lane(schema.StreamMedia).Play(counting(10))
	run(t, e, 1)
	if board.room != nil {
		t.Errorf("a board alone was handed a room of %v", board.room)
	}
}

func TestTheBoardIsFedOnlyWhileAudioIsHere(t *testing.T) {
	e := engine(&fakeOutput{})
	run(t, e, 1)
	if e.Feeding() {
		t.Error("an empty engine reads as feeding the board")
	}
	e.Lane(schema.StreamMedia).Play(make([]int16, 10))
	run(t, e, 1)
	if !e.Feeding() {
		t.Error("queued silence did not count as feeding the board")
	}
	e.Add(&fakeOutput{})
	e.SetLocal(false)
	e.Lane(schema.StreamMedia).Play(counting(10))
	run(t, e, 1)
	if e.Feeding() {
		t.Error("audio that went only to another output fed the board")
	}
}

func TestAPartFilledPeriodIsASplice(t *testing.T) {
	e := engine(&fakeOutput{})
	e.Lane(schema.StreamMedia).Play(counting(4))
	run(t, e, 1)
	if e.Splices() != 1 {
		t.Errorf("spliced %d times, want 1", e.Splices())
	}
	e.Lane(schema.StreamMedia).Play(counting(10))
	run(t, e, 1)
	if e.Splices() != 1 {
		t.Errorf("a full period counted as a splice: %d", e.Splices())
	}
}

func TestSilenceIsOnlyAnUnderrunAfterAudio(t *testing.T) {
	e := engine(&fakeOutput{})
	run(t, e, 2)
	if e.Underruns() != 0 {
		t.Errorf("an idle engine reported %d underruns", e.Underruns())
	}
	e.Lane(schema.StreamMedia).Play(counting(10))
	run(t, e, 3)
	if e.Underruns() != 1 {
		t.Errorf("underran %d times, want 1", e.Underruns())
	}
}
