package airplay

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"time"

	"github.com/ygelfand/libcountertop/pkg/audio/analysis"
	"github.com/ygelfand/libcountertop/pkg/audio/resample"
	"github.com/ygelfand/libcountertop/pkg/media/nowplaying"
	"github.com/ygelfand/libcountertop/pkg/media/playback"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

const (
	readAhead   = 250 * time.Millisecond
	silenceLead = 100 * time.Millisecond
	audioGap    = 150 * time.Millisecond
	mostAudio   = 500 * time.Millisecond
	mostSynced  = 4 * time.Second
)

var (
	_ playback.Source    = (*sound)(nil)
	_ playback.ReadAhead = (*sound)(nil)
	_ playback.Placer    = (*sound)(nil)
	_ playback.Artwork   = (*sound)(nil)
)

type sound struct {
	client     string
	rate       int
	channels   int
	mode       schema.AirPlayAudioMode
	lead       func() time.Duration
	disconnect func()

	done  chan struct{}
	ended sync.Once

	mu       sync.Mutex
	quiet    time.Time
	silenced int64
	pending  []chunk
	queued   int
	heard    time.Time
	from     int
	convert  *resample.Rational

	now        track
	art        []byte
	progress   progress
	progressed time.Time
	halted     time.Time
	control    *controller
}

type chunk struct {
	due time.Time
	pcm []int16
}

func newSound(
	client string,
	rate, channels int,
	mode schema.AirPlayAudioMode,
	disconnect func(),
) *sound {
	return &sound{
		client:     client,
		rate:       rate,
		channels:   channels,
		mode:       mode,
		disconnect: disconnect,
		done:       make(chan struct{}),
	}
}

func (s *sound) ahead() time.Duration {
	if s.lead == nil {
		return readAhead
	}
	return s.lead()
}

func (s *sound) hear(a audio) {
	pcm := remix(a.pcm, a.channels, s.channels)
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if a.rate != s.rate {
		if s.convert == nil || s.from != a.rate {
			s.convert, s.from = resample.NewRational(a.rate, s.rate, s.channels), a.rate
		}
		pcm = s.convert.Run(pcm)
	}
	c := chunk{pcm: pcm}
	most := mostAudio
	if s.mode.Synced() {
		most = mostSynced
		if a.due > 0 {
			c.due = now.Add(a.due)
		}
	}
	s.pending = append(s.pending, c)
	s.queued += len(pcm)
	limit := int(most*time.Duration(s.rate)/time.Second) * s.channels
	for s.queued > limit {
		over, first := s.queued-limit, &s.pending[0]
		if len(first.pcm) > over {
			first.pcm = first.pcm[over:]
			s.queued = limit
			break
		}
		s.queued -= len(first.pcm)
		s.pending = s.pending[1:]
	}
	s.heard = now
}

func (s *sound) take(pcm []int16, now time.Time) int {
	n := 0
	heard := now.Add(s.ahead())
	for n < len(pcm) && len(s.pending) > 0 {
		c := &s.pending[0]
		if !c.due.IsZero() && heard.Before(c.due) {
			break
		}
		k := copy(pcm[n:], c.pcm)
		n += k
		s.queued -= k
		c.pcm = c.pcm[k:]
		if len(c.pcm) == 0 {
			s.pending = s.pending[1:]
		}
	}
	return n
}

func (s *sound) end() { s.ended.Do(func() { close(s.done) }) }

func (s *sound) Read(ctx context.Context, pcm []int16) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	select {
	case <-s.done:
		return 0, io.EOF
	default:
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if n := s.take(pcm[:len(pcm)/s.channels*s.channels], now); n > 0 {
		s.quiet = time.Time{}
		return n, nil
	}
	if len(s.pending) > 0 || (!s.heard.IsZero() && now.Sub(s.heard) < audioGap) {
		return 0, nil
	}
	if s.quiet.IsZero() {
		s.quiet, s.silenced = now, 0
	}
	due := int64((now.Sub(s.quiet) + silenceLead) * time.Duration(s.rate) / time.Second)
	n := min(int64(len(pcm)/s.channels), due-s.silenced)
	if n <= 0 {
		return 0, nil
	}
	s.silenced += n
	out := pcm[:int(n)*s.channels]
	clear(out)
	return len(out), nil
}

func (s *sound) Start() time.Duration { return 0 }

func (s *sound) ReadAhead() time.Duration { return readAhead }

func (s *sound) titled(t track) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.now = t
}

func (s *sound) drawn(art []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.art = art
}

func (s *sound) placed(p progress, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.progress, s.progressed = p, at
}

func (s *sound) Showing() playback.Showing {
	s.mu.Lock()
	defer s.mu.Unlock()
	title := s.now.title
	if title == "" {
		title = s.client
	}
	controlled := s.control != nil
	return playback.Showing{
		Title:       title,
		Artist:      s.now.artist,
		Album:       s.now.album,
		Length:      s.progress.length,
		HasNext:     controlled,
		HasPrevious: controlled,
		NoPause:     !controlled,
	}
}

func (s *sound) controlled(c *controller) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.control = c
}

func (s *sound) command(name string) {
	s.mu.Lock()
	c := s.control
	s.mu.Unlock()
	if c == nil {
		return
	}
	safe.Go("airplay dacp", func() {
		if err := c.send(context.Background(), name); err != nil {
			slog.Warn(
				"airplay remote command failed",
				"client",
				s.client,
				"command",
				name,
				"err",
				err,
			)
		}
	})
}

func (s *sound) Artwork() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.art
}

func (s *sound) halt(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.halted.IsZero() {
		return
	}
	s.halted = now
	s.pending, s.queued = nil, 0
}

func (s *sound) wake(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.halted.IsZero() {
		return false
	}
	if !s.progressed.IsZero() {
		s.progressed = s.progressed.Add(now.Sub(s.halted))
	}
	s.halted = time.Time{}
	return true
}

func (s *sound) Place() (time.Duration, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.progressed.IsZero() {
		return 0, false
	}
	since := time.Since(s.progressed)
	if !s.halted.IsZero() {
		since = max(s.halted.Sub(s.progressed), 0)
	}
	at := s.progress.at + since
	if s.progress.length > 0 {
		at = min(at, s.progress.length)
	}
	return at, true
}

func (s *sound) Label() string { return "AirPlay" }

func (s *sound) Brand() nowplaying.Brand { return nowplaying.AirPlay }

func (s *sound) Play()     { s.command("playpause") }
func (s *sound) Pause()    { s.command("playpause") }
func (s *sound) Stop()     { s.disconnect() }
func (s *sound) Next()     { s.command("nextitem") }
func (s *sound) Previous() { s.command("previtem") }

func remix(pcm []int16, from, to int) []int16 {
	if from == to {
		return pcm
	}
	mono := analysis.Mono(pcm, from, nil)
	if to == 1 {
		return mono
	}
	out := make([]int16, 0, len(mono)*to)
	for _, v := range mono {
		for range to {
			out = append(out, v)
		}
	}
	return out
}
