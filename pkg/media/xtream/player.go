package xtream

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/cast"
	"github.com/ygelfand/libcountertop/pkg/media/playback"
	"github.com/ygelfand/libcountertop/pkg/media/urlplayer"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
)

const (
	liveType   = "application/x-mpegurl"
	watchEvery = time.Second
)

type PlayerOptions struct {
	Output   playback.Output
	Target   func() playback.Target
	Resample func(from int) func(stereo []int16) []int16
	HTTP     *http.Client
	Changed  func()
}

type Player struct {
	o PlayerOptions

	mu      sync.Mutex
	player  *urlplayer.Player
	playing *playing
}

type playing struct {
	key    string
	cancel context.CancelFunc
}

func NewPlayer(o PlayerOptions) *Player { return &Player{o: o} }

func ChannelKey(ch Channel) string { return "live:" + strconv.FormatInt(ch.ID, 10) }

func MovieKey(m Movie) string { return "movie:" + strconv.FormatInt(m.ID, 10) }

func EpisodeKey(e Episode) string { return "episode:" + e.ID }

func (p *Player) Play(c *Client, ch Channel) error {
	url := c.LiveURL(ch.ID)
	return p.load(ChannelKey(ch), cast.Media{
		ContentID:   url,
		ContentURL:  url,
		ContentType: liveType,
		StreamType:  "LIVE",
		Live:        true,
		Metadata:    titled(ch.Name, "", ch.Logo),
	})
}

func (p *Player) PlayMovie(c *Client, m Movie, length time.Duration) error {
	url := c.MovieURL(m)
	return p.load(MovieKey(m), cast.Media{
		ContentID:  url,
		ContentURL: url,
		StreamType: "BUFFERED",
		Duration:   length.Seconds(),
		Metadata:   titled(m.Name, "", m.Poster),
	})
}

func (p *Player) PlayEpisode(c *Client, s Show, e Episode) error {
	url := c.EpisodeURL(e)
	return p.load(EpisodeKey(e), cast.Media{
		ContentID:  url,
		ContentURL: url,
		StreamType: "BUFFERED",
		Duration:   e.Length.Seconds(),
		Metadata:   titled(e.Title, s.Name, first(text(e.Picture), text(s.Cover))),
	})
}

func titled(title, subtitle, picture string) cast.Metadata {
	md := cast.Metadata{Title: title, Subtitle: subtitle}
	if picture != "" {
		md.Images = []cast.Image{{URL: picture}}
	}
	return md
}

func (p *Player) load(key string, media cast.Media) error {
	p.mu.Lock()
	if p.player == nil {
		p.player = urlplayer.New(urlplayer.Options{
			HTTP:     p.o.HTTP,
			Output:   p.o.Output,
			Resample: p.o.Resample,
			Screen:   true,
			Target:   p.o.Target,
			Ready:    p.changed,
			Finished: p.finished,
		})
	}
	player := p.player
	before := p.playing
	ctx, cancel := context.WithCancel(context.Background())
	now := &playing{key: key, cancel: cancel}
	p.playing = now
	p.mu.Unlock()
	if before != nil {
		before.cancel()
	}
	if err := player.Load(media, 0, true); err != nil {
		p.end(now)
		p.o.Output.Failed(err)
		return err
	}
	safe.Go("iptv follow", func() { p.follow(ctx, player, now) })
	p.changed()
	return nil
}

func (p *Player) follow(ctx context.Context, player *urlplayer.Player, now *playing) {
	watch := time.NewTicker(watchEvery)
	defer watch.Stop()
	var seen bool
	for {
		select {
		case <-ctx.Done():
			return
		case <-watch.C:
		}
		if err := player.Failed(); err != nil {
			slog.Warn("iptv play", "item", now.key, "err", err)
			p.end(now)
			return
		}
		_, shown := player.Shown()
		if shown {
			seen = true
		}
		if seen && !shown {
			p.end(now)
			return
		}
	}
}

func (p *Player) end(now *playing) {
	p.mu.Lock()
	if p.playing != now {
		p.mu.Unlock()
		return
	}
	p.playing = nil
	p.mu.Unlock()
	now.cancel()
	p.changed()
}

func (p *Player) Stop() {
	p.mu.Lock()
	player, now := p.player, p.playing
	p.mu.Unlock()
	if player != nil {
		_ = player.Stop()
	}
	if now != nil {
		p.end(now)
	}
}

func (p *Player) Starting() (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.playing == nil || p.player == nil || p.player.Ready() {
		return "", false
	}
	return p.playing.key, true
}

func (p *Player) finished() {
	p.mu.Lock()
	now := p.playing
	p.mu.Unlock()
	if now != nil {
		p.end(now)
	}
}

func (p *Player) changed() {
	if p.o.Changed != nil {
		p.o.Changed()
	}
}
