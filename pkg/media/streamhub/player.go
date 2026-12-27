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
	failShown  = 15 * time.Second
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
	// Track is the audio track asked for, empty for the server's default.
	Track string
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
	open       func(finished func(), broke func(error)) screen
	tick       time.Duration
	retryAfter time.Duration
	failFor    time.Duration

	zap sync.Mutex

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
	track   string
	tracks  []Track
	cancel  context.CancelFunc
	tries   int
	parked  bool
	seen    bool
	err     error
}

type failure struct {
	now Playing
	err error
	at  time.Time
}

// remote keeps the player's own controls and hears of a stream that breaks mid-play, which
// urlplayer reports nowhere else.
type remote struct {
	up    *urlplayer.Player
	broke func(error)
}

func (r *remote) Play() error              { return r.up.Play() }
func (r *remote) Pause() error             { return r.up.Pause() }
func (r *remote) Stop() error              { return r.up.Stop() }
func (r *remote) Seek(time.Duration) error { return nil }
func (r *remote) Failed(err error)         { r.broke(err) }

func NewPlayer(o PlayerOptions, c *Client) *Player {
	p := &Player{o: o, client: c, tick: watchEvery, retryAfter: retryWait, failFor: failShown}
	p.open = func(finished func(), broke func(error)) screen {
		r := &remote{broke: broke}
		r.up = urlplayer.New(urlplayer.Options{
			HTTP:     c.HTTP(),
			Output:   o.Output,
			Resample: o.Resample,
			Screen:   true,
			Target:   o.Target,
			Remote:   r,
			Ready:    p.changed,
			Finished: finished,
		})
		return r.up
	}
	return p
}

func (p *Player) Play(now Playing) error { return p.play(now, 0, nil) }

// Switch plays the channel again with another audio track, unless that channel has been left
// or already plays it.
func (p *Player) Switch(ref, track string) error {
	p.mu.Lock()
	pl := p.playing
	p.mu.Unlock()
	if pl == nil || pl.now.Channel.Ref != ref || pl.track == track {
		return nil
	}
	now := pl.now
	now.Track = track
	return p.play(now, 0, pl)
}

// Tracks is the audio tracks of the channel playing and the id of the one heard.
func (p *Player) Tracks() ([]Track, string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.playing == nil {
		return nil, ""
	}
	return p.playing.tracks, p.playing.track
}

// play frees the receiver's tuner before asking for the next channel, and never has two
// requests for a channel out at once: the receiver has one tuner, and the server keeps a
// session, and the tuner with it, until it is told to stop. A play for only goes ahead just
// while only is still the channel playing.
func (p *Player) play(now Playing, tries int, only *playing) error {
	p.mu.Lock()
	if only != nil && p.playing != only {
		p.mu.Unlock()
		return nil
	}
	p.turn++
	mine := p.turn
	old := p.playing
	p.playing, p.starting, p.failed = nil, &now, nil
	p.mu.Unlock()
	p.changed()

	p.zap.Lock()
	defer p.zap.Unlock()
	p.release(old)
	if !p.mine(mine) {
		return nil
	}
	ctx, done := context.WithTimeout(context.Background(), startTime)
	s, err := p.client.Start(ctx, now.Channel.Ref, now.Track)
	done()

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
		p.fail(now, err)
		p.mu.Unlock()
		p.changed()
		return err
	}
	if p.screen == nil {
		p.screen = p.open(p.finished, p.broke)
	}
	sc := p.screen
	ctx, cancel := context.WithCancel(context.Background())
	pl := &playing{
		now: now, session: s.ID, track: s.Track, tracks: s.Tracks, cancel: cancel, tries: tries,
	}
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

func (p *Player) mine(turn int) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.turn == turn
}

// fail is called with mu held.
func (p *Player) fail(now Playing, err error) {
	p.failed = &failure{now: now, err: err, at: time.Now()}
	time.AfterFunc(p.failFor, p.changed)
}

func (p *Player) broke(err error) {
	p.mu.Lock()
	// Before its picture shows, a failure heard here can belong to the channel just left.
	if p.playing != nil && p.playing.seen {
		p.playing.err = err
	}
	p.mu.Unlock()
}

func (p *Player) Stop() {
	p.mu.Lock()
	p.turn++
	pl, sc := p.playing, p.screen
	p.playing, p.starting, p.failed = nil, nil, nil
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
	p.release(pl)
	p.mu.Lock()
	if p.playing == pl {
		p.playing = nil
		p.fail(pl.now, err)
	}
	p.mu.Unlock()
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

func (p *Player) follow(ctx context.Context, sc screen, pl *playing) {
	tick := time.NewTicker(p.tick)
	defer tick.Stop()
	gone := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		p.mu.Lock()
		parked, seen, err := pl.parked, pl.seen, pl.err
		p.mu.Unlock()
		_, shown := sc.Shown()
		paused := sc.Paused()
		switch {
		case parked && !shown:
			p.letGo(pl)
			return
		case parked && !paused:
			_ = p.play(pl.now, pl.tries, pl)
			return
		case parked:
			continue
		case paused && shown:
			p.mu.Lock()
			pl.parked = true
			id := pl.session
			pl.session = ""
			p.mu.Unlock()
			p.end(id)
			p.changed()
			continue
		}
		if err == nil {
			err = sc.Failed()
		}
		if err != nil {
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
			_ = p.play(pl.now, pl.tries+1, pl)
			return
		}
		switch {
		case shown && !seen:
			p.mu.Lock()
			pl.seen = true
			p.mu.Unlock()
			p.changed()
		case seen && !shown && !gone:
			// A stream that broke loses its picture a moment before its failure arrives.
			gone = true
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
	if p.failed == nil || time.Since(p.failed.at) > p.failFor {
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
