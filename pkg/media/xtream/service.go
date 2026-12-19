package xtream

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
	setting "github.com/ygelfand/libcountertop/pkg/settings"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
	"github.com/ygelfand/libcountertop/pkg/settings/storage"
)

const (
	callTime    = 20 * time.Second
	guideMost   = 6
	listStale   = 30 * time.Minute
	guideRetry  = 5 * time.Minute
	guideAtOnce = 4
	pictureMost = 4 << 20
)

type Status int

const (
	NoAccount Status = iota
	Connecting
	Ready
	Refused
	Unreachable
)

type Options struct {
	Settings storage.Section[schema.IPTV]
	Device   uint32
	HTTP     *http.Client
	Player   PlayerOptions
	Redraw   func()
}

type shelf[T any] struct {
	items  []T
	err    error
	at     time.Time
	busy   bool
	loaded bool
}

type Service struct {
	o       Options
	player  *Player
	knobs   *setting.Controls[schema.IPTV]
	guiding chan struct{}

	mu         sync.Mutex
	status     Status
	problem    error
	client     *Client
	account    Account
	generation int
	categories *shelf[Category]
	channels   map[string]*shelf[Channel]
	guides     map[int64]*shelf[Programme]
	movieKinds *shelf[Category]
	movies     map[string]*shelf[Movie]
	movieInfo  map[int64]*shelf[MovieDetails]
	showKinds  *shelf[Category]
	shows      map[string]*shelf[Show]
	showInfo   map[int64]*shelf[ShowDetails]
}

func New(o Options) *Service {
	s := &Service{o: o, player: NewPlayer(o.Player), guiding: make(chan struct{}, guideAtOnce)}
	s.knobs = &setting.Controls[schema.IPTV]{
		Table:  NewTable(),
		Device: o.Device,
		Read:   o.Settings.Read,
		Save:   s.save,
	}
	s.clear()
	return s
}

func (s *Service) Name() string { return "iptv" }

func (s *Service) Settings() *setting.Controls[schema.IPTV] { return s.knobs }

func (s *Service) Entities() []esphome.Entity { return s.knobs.Entities() }

func (s *Service) Restore(c schema.IPTV) {
	s.knobs.PublishFrom(c)
	s.Open()
}

func (s *Service) Player() *Player { return s.player }

func (s *Service) save(st Setting, v string) error {
	before := s.o.Settings.Read()
	if err := setting.Store(s.o.Settings, st, v); err != nil {
		return err
	}
	if s.o.Settings.Read() != before {
		s.forget()
		s.Open()
	}
	return nil
}

func (s *Service) clear() {
	s.categories = &shelf[Category]{}
	s.channels = map[string]*shelf[Channel]{}
	s.guides = map[int64]*shelf[Programme]{}
	s.movieKinds = &shelf[Category]{}
	s.movies = map[string]*shelf[Movie]{}
	s.movieInfo = map[int64]*shelf[MovieDetails]{}
	s.showKinds = &shelf[Category]{}
	s.shows = map[string]*shelf[Show]{}
	s.showInfo = map[int64]*shelf[ShowDetails]{}
}

func keyed[K comparable, T any](m map[K]*shelf[T], k K) func() *shelf[T] {
	return func() *shelf[T] {
		sh, ok := m[k]
		if !ok {
			sh = &shelf[T]{}
			m[k] = sh
		}
		return sh
	}
}

func single[T any](items []T, loaded bool, err error) (T, bool, error) {
	var zero T
	if len(items) == 0 {
		return zero, loaded, err
	}
	return items[0], loaded, err
}

func (s *Service) MovieCategories() ([]Category, bool, error) {
	return load(s, func() *shelf[Category] { return s.movieKinds },
		func(ctx context.Context, c *Client) ([]Category, error) { return c.MovieCategories(ctx) })
}

func (s *Service) Movies(category string) ([]Movie, bool, error) {
	return load(s, keyed(s.movies, category),
		func(ctx context.Context, c *Client) ([]Movie, error) { return c.Movies(ctx, category) })
}

func (s *Service) MovieDetails(m Movie) (MovieDetails, bool, error) {
	return single(load(s, keyed(s.movieInfo, m.ID),
		func(ctx context.Context, c *Client) ([]MovieDetails, error) {
			d, err := c.MovieDetails(ctx, m)
			return []MovieDetails{d}, err
		}))
}

func (s *Service) ShowCategories() ([]Category, bool, error) {
	return load(s, func() *shelf[Category] { return s.showKinds },
		func(ctx context.Context, c *Client) ([]Category, error) { return c.ShowCategories(ctx) })
}

func (s *Service) Shows(category string) ([]Show, bool, error) {
	return load(s, keyed(s.shows, category),
		func(ctx context.Context, c *Client) ([]Show, error) { return c.Shows(ctx, category) })
}

func (s *Service) ShowDetails(sh Show) (ShowDetails, bool, error) {
	return single(load(s, keyed(s.showInfo, sh.ID),
		func(ctx context.Context, c *Client) ([]ShowDetails, error) {
			d, err := c.ShowDetails(ctx, sh)
			return []ShowDetails{d}, err
		}))
}

func (s *Service) PlayMovie(m Movie, length time.Duration) error {
	c, err := s.signedIn()
	if err != nil {
		return err
	}
	return s.player.PlayMovie(c, m, length)
}

func (s *Service) PlayEpisode(sh Show, e Episode) error {
	c, err := s.signedIn()
	if err != nil {
		return err
	}
	return s.player.PlayEpisode(c, sh, e)
}

func (s *Service) signedIn() (*Client, error) {
	s.mu.Lock()
	c := s.client
	s.mu.Unlock()
	if c == nil {
		return nil, errors.New("xtream: not signed in")
	}
	return c, nil
}

func (s *Service) forget() {
	s.player.Stop()
	s.mu.Lock()
	s.generation++
	s.status, s.problem, s.client, s.account = NoAccount, nil, nil, Account{}
	s.clear()
	s.mu.Unlock()
	s.redraw()
}

func (s *Service) Status() Status {
	if !s.o.Settings.Read().Complete() {
		return NoAccount
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

func (s *Service) Problem() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.problem
}

func (s *Service) Account() Account {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.account
}

func (s *Service) Open() {
	c := s.o.Settings.Read()
	if !c.Complete() {
		return
	}
	s.mu.Lock()
	if s.client != nil || s.status == Connecting {
		if s.client != nil && time.Since(s.categories.at) > listStale && !s.categories.busy {
			s.clear()
		}
		s.mu.Unlock()
		return
	}
	s.status = Connecting
	generation := s.generation
	s.mu.Unlock()
	safe.Go("iptv connect", func() { s.connect(c, generation) })
}

func (s *Service) Retry() {
	s.mu.Lock()
	if s.status == Connecting {
		s.mu.Unlock()
		return
	}
	s.status, s.client = NoAccount, nil
	s.mu.Unlock()
	s.Open()
}

func (s *Service) connect(c schema.IPTV, generation int) {
	ctx, cancel := context.WithTimeout(context.Background(), callTime)
	defer cancel()
	client, err := NewClient(c.Server, c.Username, c.Password, s.o.HTTP)
	var a Account
	if err == nil {
		a, err = client.SignIn(ctx)
	}
	s.mu.Lock()
	if generation != s.generation {
		s.mu.Unlock()
		return
	}
	switch {
	case errors.Is(err, ErrSignIn), errors.Is(err, ErrExpired):
		s.status, s.problem = Refused, err
	case err != nil:
		s.status, s.problem = Unreachable, err
	default:
		s.status, s.problem, s.client, s.account = Ready, nil, client, a
		s.clear()
	}
	s.mu.Unlock()
	if err != nil {
		slog.Warn("iptv sign-in", "err", err)
	} else {
		slog.Info("iptv signed in", "status", a.Status, "connections", a.MaxConnections)
	}
	s.redraw()
}

func (s *Service) Categories() ([]Category, bool, error) {
	return load(s, func() *shelf[Category] { return s.categories },
		func(ctx context.Context, c *Client) ([]Category, error) { return c.LiveCategories(ctx) })
}

func (s *Service) Channels(category string) ([]Channel, bool, error) {
	return load(
		s,
		keyed(s.channels, category),
		func(ctx context.Context, c *Client) ([]Channel, error) { return c.LiveChannels(ctx, category) },
	)
}

func (s *Service) Guide(channel int64, now time.Time) ([]Programme, bool, error) {
	return load(s, func() *shelf[Programme] {
		sh, ok := s.guides[channel]
		if ok && sh.loaded && !sh.busy && guideOld(sh, now) {
			sh = nil
		}
		if sh == nil {
			sh = &shelf[Programme]{}
			s.guides[channel] = sh
		}
		return sh
	}, func(ctx context.Context, c *Client) ([]Programme, error) {
		select {
		case s.guiding <- struct{}{}:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		defer func() { <-s.guiding }()
		return c.Guide(ctx, channel, guideMost)
	})
}

func (s *Service) Fetch(ctx context.Context, picture string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, picture, nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.o.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("xtream: picture: %s", resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, pictureMost))
}

func guideOld(sh *shelf[Programme], now time.Time) bool {
	if sh.err != nil || len(sh.items) == 0 {
		return now.Sub(sh.at) > guideRetry
	}
	return !sh.items[0].End.After(now)
}

func (s *Service) Play(ch Channel) error {
	c, err := s.signedIn()
	if err != nil {
		return err
	}
	return s.player.Play(c, ch)
}

func load[T any](
	s *Service,
	which func() *shelf[T],
	get func(context.Context, *Client) ([]T, error),
) ([]T, bool, error) {
	s.mu.Lock()
	sh := which()
	c := s.client
	due := c != nil && !sh.busy && !sh.loaded
	if due {
		sh.busy = true
	}
	items, loaded, err := sh.items, sh.loaded, sh.err
	s.mu.Unlock()
	if due {
		safe.Go("iptv load", func() {
			ctx, cancel := context.WithTimeout(context.Background(), callTime)
			defer cancel()
			got, err := get(ctx, c)
			s.mu.Lock()
			sh.items, sh.err, sh.at, sh.busy, sh.loaded = got, err, time.Now(), false, true
			s.mu.Unlock()
			if err != nil {
				slog.Warn("iptv load", "err", err)
			}
			s.redraw()
		})
	}
	return items, loaded, err
}

func (s *Service) redraw() {
	if s.o.Redraw != nil {
		s.o.Redraw()
	}
}
