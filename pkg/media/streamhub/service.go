package streamhub

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
	setting "github.com/ygelfand/libcountertop/pkg/settings"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
	"github.com/ygelfand/libcountertop/pkg/settings/storage"
)

const (
	listLife   = 10 * time.Minute
	nowLife    = 30 * time.Second
	retryLife  = 10 * time.Second
	guideAtOne = 6
	piconPath  = "/picon/"
	piconLeast = 100
	piconMost  = 2 << 20
)

type Status int

const (
	NoServer Status = iota
	SignedOut
	Connecting
	Ready
	Refused
	Unreachable
)

type Options struct {
	Settings storage.Section[schema.StreamHub]
	Device   uint32
	HTTP     *http.Client
	Player   PlayerOptions
	Redraw   func()
}

type Service struct {
	o      Options
	client *Client
	player *Player
	knobs  *setting.Controls[schema.StreamHub]
	guide  chan struct{}
	retry  time.Duration

	mu        sync.Mutex
	bouquets  *shelf[[]Bouquet]
	channels  map[string]*shelf[[]Channel]
	now       map[string]*shelf[On]
	schedules map[string]*shelf[[]Event]
}

type shelf[T any] struct {
	value  T
	err    error
	at     time.Time
	busy   bool
	loaded bool
}

func New(o Options) *Service {
	s := &Service{o: o, guide: make(chan struct{}, guideAtOne), retry: retryLife}
	s.client = NewClient(o.HTTP, func() Account {
		c := o.Settings.Read()
		return Account{Server: c.Server, Username: c.Username, Password: c.Password}
	})
	if o.Player.Changed == nil {
		o.Player.Changed = s.redraw
	}
	s.player = NewPlayer(o.Player, s.client)
	s.knobs = &setting.Controls[schema.StreamHub]{
		Table:  NewTable(),
		Device: o.Device,
		Read:   o.Settings.Read,
		Save:   s.save,
	}
	s.clear()
	return s
}

func (s *Service) Name() string { return "streamhub" }

func (s *Service) Settings() *setting.Controls[schema.StreamHub] { return s.knobs }

func (s *Service) Entities() []esphome.Entity { return s.knobs.Entities() }

func (s *Service) Restore(c schema.StreamHub) { s.knobs.PublishFrom(c) }

func (s *Service) Player() *Player { return s.player }

func (s *Service) save(st Setting, v string) error {
	if err := setting.Store(s.o.Settings, st, v); err != nil {
		return err
	}
	s.player.Stop()
	s.client.Forget()
	s.clear()
	s.redraw()
	return nil
}

func (s *Service) clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.bouquets = &shelf[[]Bouquet]{}
	s.channels = map[string]*shelf[[]Channel]{}
	s.now = map[string]*shelf[On]{}
	s.schedules = map[string]*shelf[[]Event]{}
}

func (s *Service) Status() Status {
	c := s.o.Settings.Read()
	switch {
	case strings.TrimSpace(c.Server) == "":
		return NoServer
	case !c.SignedIn():
		return SignedOut
	}
	all, loaded, err := s.Bouquets()
	switch {
	case !loaded:
		return Connecting
	case err == nil || len(all) > 0:
		return Ready
	case errors.Is(err, ErrLogin):
		return Refused
	}
	return Unreachable
}

func (s *Service) Open() {
	if s.o.Settings.Read().SignedIn() {
		_, _, _ = s.Bouquets()
	}
}

// read hands back what a shelf holds and, when that is missing or old, fetches it again
// behind the caller's back. A failed fetch keeps the old value and is tried again sooner.
func read[T any](
	s *Service, sh *shelf[T], life time.Duration, get func(context.Context) (T, error),
) (T, bool, error) {
	if sh.err != nil {
		life = s.retry
	}
	if !sh.busy && (!sh.loaded || time.Since(sh.at) > life) && !errors.Is(sh.err, ErrLogin) {
		sh.busy = true
		safe.Go("streamhub load", func() {
			ctx, done := context.WithTimeout(context.Background(), callTime)
			value, err := get(ctx)
			done()
			s.mu.Lock()
			if err == nil || !sh.loaded {
				sh.value = value
			}
			sh.err, sh.at, sh.busy, sh.loaded = err, time.Now(), false, true
			s.mu.Unlock()
			s.redraw()
		})
	}
	return sh.value, sh.loaded, sh.err
}

func (s *Service) Bouquets() ([]Bouquet, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return read(s, s.bouquets, listLife, s.client.Bouquets)
}

func (s *Service) Channels(bouquet string) ([]Channel, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sh := s.channels[bouquet]
	if sh == nil {
		sh = &shelf[[]Channel]{}
		s.channels[bouquet] = sh
	}
	return read(s, sh, listLife, func(ctx context.Context) ([]Channel, error) {
		return s.client.Channels(ctx, bouquet)
	})
}

func (s *Service) Now(bouquet string) On {
	s.mu.Lock()
	defer s.mu.Unlock()
	sh := s.now[bouquet]
	if sh == nil {
		sh = &shelf[On]{}
		s.now[bouquet] = sh
	}
	on, _, _ := read(s, sh, nowLife, func(ctx context.Context) (On, error) {
		return s.client.Now(ctx, bouquet)
	})
	return on
}

func (s *Service) Schedule(ref string) ([]Event, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sh := s.schedules[ref]
	if sh == nil {
		sh = &shelf[[]Event]{}
		s.schedules[ref] = sh
	}
	events, loaded, _ := read(s, sh, listLife, func(context.Context) ([]Event, error) {
		// The receiver's web interface slows to a crawl when asked for many guides at once.
		s.guide <- struct{}{}
		defer func() { <-s.guide }()
		ctx, done := context.WithTimeout(context.Background(), callTime)
		defer done()
		return s.client.Schedule(ctx, ref)
	})
	return events, loaded
}

func (s *Service) Bouquet() (Bouquet, bool) {
	saved := s.o.Settings.Read().Bouquet
	all, _, _ := s.Bouquets()
	for _, b := range all {
		if b.Ref == saved {
			return b, true
		}
	}
	if len(all) == 0 {
		return Bouquet{}, false
	}
	return all[0], true
}

func (s *Service) Choose(b Bouquet) {
	if err := s.o.Settings.Update(func(c *schema.StreamHub) { c.Bouquet = b.Ref }); err != nil {
		slog.Error("saving the streamhub bouquet failed", "err", err)
	}
	s.redraw()
}

func (s *Service) Watch(bouquet string, ch Channel) error {
	err := s.o.Settings.Update(func(c *schema.StreamHub) { c.Bouquet, c.Channel = bouquet, ch.Ref })
	if err != nil {
		slog.Error("saving the streamhub channel failed", "err", err)
	}
	s.mu.Lock()
	var programme string
	if sh := s.now[bouquet]; sh != nil {
		programme = sh.value.For(ch.Ref).Title
	}
	s.mu.Unlock()
	return s.player.Play(Playing{
		Bouquet: bouquet, Channel: ch, Programme: programme,
		Track: s.o.Settings.Read().Tracks[ch.Ref],
	})
}

// PickTrack remembers an audio track for a channel and switches to it if that channel plays.
func (s *Service) PickTrack(ref, track string) error {
	err := s.o.Settings.Update(func(c *schema.StreamHub) {
		if c.Tracks == nil {
			c.Tracks = map[string]string{}
		}
		c.Tracks[ref] = track
	})
	if err != nil {
		slog.Error("saving the streamhub audio track failed", "err", err)
	}
	return s.player.Switch(ref, track)
}

func (s *Service) Watching() (Playing, bool) {
	if now, ok := s.player.Starting(); ok {
		return now, true
	}
	return s.player.Now()
}

func (s *Service) Step(by int) (Channel, bool) {
	now, ok := s.Watching()
	if !ok {
		return Channel{}, false
	}
	listed, _, _ := s.Channels(now.Bouquet)
	all := Tunable(listed)
	if len(all) == 0 {
		return Channel{}, false
	}
	at := 0
	for i, c := range all {
		if c.Ref == now.Channel.Ref {
			at = i
			break
		}
	}
	next := all[((at+by)%len(all)+len(all))%len(all)]
	safe.Go("streamhub zap", func() {
		if err := s.Watch(now.Bouquet, next); err != nil {
			slog.Warn("streamhub zap", "channel", next.Name, "err", err)
		}
	})
	return next, true
}

func (s *Service) Picon(ref string) string { return piconPath + url.PathEscape(ref) }

func (s *Service) Fetch(ctx context.Context, picture string) ([]byte, error) {
	if !strings.HasPrefix(picture, piconPath) {
		return nil, ErrEmpty
	}
	var raw []byte
	if err := s.client.call(ctx, http.MethodGet, picture, nil, nil, &raw); err != nil {
		return nil, err
	}
	if len(raw) < piconLeast || len(raw) > piconMost {
		return nil, ErrEmpty
	}
	return raw, nil
}

func (s *Service) redraw() {
	if s.o.Redraw != nil {
		s.o.Redraw()
	}
}
