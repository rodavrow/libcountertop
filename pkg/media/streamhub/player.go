package streamhub

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/cast"
	"github.com/ygelfand/libcountertop/pkg/media/playback"
	"github.com/ygelfand/libcountertop/pkg/media/urlplayer"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
)

const (
	startTime  = 30 * time.Second
	watchEvery = time.Second
	retryWait  = 3 * time.Second
	retries    = 1
)

type PlayerOptions struct {
	Output   playback.Output
	Target   func() playback.Target
	Resample func(from int) func(stereo []int16) []int16
	Changed  func()
}

type Playing struct {
	Bouquet   string
	Channel   Channel
	Programme string
}

type screen interface {
	Load(m cast.Media, at time.Duration, play bool) error
	Stop() error
	Failed() error
	Shown() (urlplayer.Shown, bool)
	Paused() bool
	Ready() bool
}

type Player struct {
	o          PlayerOptions
	client     *Client
	open       func(finished func()) screen
	tick       time.Duration
	retryAfter time.Duration

	loading sync.Mutex

	mu       sync.Mutex
	screen   screen
	turn     int
	starting *Playing
	playing  *playing
	failed   *failure
}

type playing struct {
	now     Playing
	session string
	cancel  context.CancelFunc
	tries   int
	parked  bool
	seen    bool
}

type failure struct {
	now Playing
	err error
}

func NewPlayer(o PlayerOptions, c *Client) *Player {
	p := &Player{o: o, client: c, tick: watchEvery, retryAfter: retryWait}
	p.open = func(finished func()) screen {
		return urlplayer.New(urlplayer.Options{
			HTTP:     c.HTTP(),
			Output:   o.Output,
			Resample: o.Resample,
			Screen:   true,
			Target:   o.Target,
			Ready:    p.changed,
			Finished: finished,
		})
	}
	return p
}

func (p *Player) Play(now Playing) error { return p.play(now, 0) }

// play frees the receiver's tuner before asking for the next channel: the server keeps a
// session, and the tuner with it, until it is told to stop.
func (p *Player) play(now Playing, tries int) error {
	p.mu.Lock()
	p.turn++
	mine := p.turn
	old := p.playing
	p.playing, p.starting, p.failed = nil, &now, nil
	p.mu.Unlock()
	p.release(old)
	p.changed()

	ctx, done := context.WithTimeout(context.Background(), startTime)
	s, err := p.client.Start(ctx, now.Channel.Ref)
	done()

	p.loading.Lock()
	defer p.loading.Unlock()
	p.mu.Lock()
	if p.turn != mine {
		p.mu.Unlock()
		if err == nil {
			p.end(s.ID)
		}
		return nil
	}
	p.starting = nil
	if err != nil {
		p.failed = &failure{now: now, err: err}
		p.mu.Unlock()
		p.changed()
		return err
	}
	if p.screen == nil {
		p.screen = p.open(p.finished)
	}
	sc := p.screen
	ctx, cancel := context.WithCancel(context.Background())
	pl := &playing{now: now, session: s.ID, cancel: cancel, tries: tries}
	p.playing = pl
	p.mu.Unlock()
	media := cast.Media{
		ContentID:   s.Playlist,
		ContentURL:  s.Playlist,
		ContentType: hlsType,
		StreamType:  "LIVE",
		Live:        true,
		Metadata:    cast.Metadata{Title: now.Channel.Name, Subtitle: now.Programme},
	}
	if err := sc.Load(media, 0, true); err != nil {
		p.drop(pl, err)
		return err
	}
	safe.Go("streamhub follow", func() { p.follow(ctx, sc, pl) })
	p.changed()
	return nil
}

func (p *Player) Stop() {
	p.mu.Lock()
	p.turn++
	pl, sc := p.playing, p.screen
	p.playing, p.starting = nil, nil
	p.mu.Unlock()
	p.release(pl)
	if sc != nil {
		_ = sc.Stop()
	}
	p.changed()
}

func (p *Player) finished() {
	p.mu.Lock()
	pl := p.playing
	p.mu.Unlock()
	p.letGo(pl)
}

func (p *Player) letGo(pl *playing) {
	if pl == nil {
		return
	}
	p.mu.Lock()
	if p.playing == pl {
		p.playing = nil
	}
	p.mu.Unlock()
	p.release(pl)
	p.changed()
}

func (p *Player) drop(pl *playing, err error) {
	p.mu.Lock()
	if p.playing == pl {
		p.playing = nil
		p.failed = &failure{now: pl.now, err: err}
	}
	p.mu.Unlock()
	p.release(pl)
	p.changed()
}

func (p *Player) release(pl *playing) {
	if pl == nil {
		return
	}
	pl.cancel()
	p.mu.Lock()
	id := pl.session
	pl.session = ""
	p.mu.Unlock()
	p.end(id)
}

func (p *Player) end(id string) {
	if id == "" {
		return
	}
	ctx, done := context.WithTimeout(context.Background(), callTime)
	defer done()
	if err := p.client.Stop(ctx, id); err != nil {
		slog.Warn("streamhub stop", "err", err)
	}
}

func (p *Player) current(pl *playing) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.playing == pl
}

func (p *Player) follow(ctx context.Context, sc screen, pl *playing) {
	tick := time.NewTicker(p.tick)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		p.mu.Lock()
		parked, seen := pl.parked, pl.seen
		p.mu.Unlock()
		paused := sc.Paused()
		switch {
		case parked && !paused:
			if p.current(pl) {
				_ = p.play(pl.now, pl.tries)
			}
			return
		case parked:
			continue
		case paused:
			p.mu.Lock()
			pl.parked = true
			id := pl.session
			pl.session = ""
			p.mu.Unlock()
			p.end(id)
			p.changed()
			continue
		}
		if err := sc.Failed(); err != nil {
			if ctx.Err() != nil {
				return
			}
			slog.Warn("streamhub play", "channel", pl.now.Channel.Name, "err", err)
			if pl.tries >= retries {
				p.drop(pl, err)
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(p.retryAfter):
			}
			if p.current(pl) {
				_ = p.play(pl.now, pl.tries+1)
			}
			return
		}
		_, shown := sc.Shown()
		switch {
		case shown && !seen:
			p.mu.Lock()
			pl.seen = true
			p.mu.Unlock()
			p.changed()
		case seen && !shown:
			p.letGo(pl)
			return
		}
	}
}

func (p *Player) Now() (Playing, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.playing == nil {
		return Playing{}, false
	}
	return p.playing.now, true
}

func (p *Player) Starting() (Playing, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case p.starting != nil:
		return *p.starting, true
	case p.playing != nil && p.screen != nil && !p.screen.Ready():
		return p.playing.now, true
	}
	return Playing{}, false
}

func (p *Player) Failed() (Playing, error, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.failed == nil {
		return Playing{}, nil, false
	}
	return p.failed.now, p.failed.err, true
}

func (p *Player) Paused() bool {
	p.mu.Lock()
	sc := p.screen
	p.mu.Unlock()
	return sc != nil && sc.Paused()
}

func (p *Player) changed() {
	if p.o.Changed != nil {
		p.o.Changed()
	}
}
