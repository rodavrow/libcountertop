package youtube

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/cast"
	"github.com/ygelfand/libcountertop/pkg/media/cast/preferences"
)

const Retry = 30 * time.Second

const firstRetry = 2 * time.Second

var themes = map[string]string{
	"2DB7CC49": ThemeMusic,
	"233637DE": ThemeYouTube,
	"32EAB1DF": ThemeTV,
}

type screens struct {
	opts cast.Env
	tv   TV

	mu       sync.Mutex
	id       preferences.YouTube
	ctx      context.Context
	stations map[string]*station
	live     map[string]bool
}

const Idle = 10 * time.Minute

func newScreens(opts cast.Env, tv TV) *screens {
	s := &screens{opts: opts, tv: tv, id: opts.Preferences.Settings().YouTube}
	if s.id.Device == "" {
		s.id.Device = uuid()
		s.save()
	}
	return s
}

func (s *screens) screen(app string) (string, string, bool) {
	theme, ok := themes[app]
	if !ok || !s.offers(theme) {
		return "", "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id := s.screenID(theme)
	return id, s.id.Device, id != ""
}

func (s *screens) offers(theme string) bool { return theme != ThemeTV || s.tv != nil }

func (s *screens) themes() []string {
	out := []string{ThemeMusic, ThemeYouTube}
	if s.tv != nil {
		out = append(out, ThemeTV)
	}
	return out
}

func (s *screens) screenID(theme string) string {
	switch theme {
	case ThemeMusic:
		return s.id.Music
	case ThemeTV:
		return s.id.TV
	}
	return s.id.Video
}

func (s *screens) setScreenID(theme, id string) {
	s.mu.Lock()
	switch theme {
	case ThemeMusic:
		s.id.Music = id
	case ThemeTV:
		s.id.TV = id
	default:
		s.id.Video = id
	}
	s.mu.Unlock()
	s.save()
}

func (s *screens) save() {
	s.mu.Lock()
	id := s.id
	s.mu.Unlock()
	if err := s.opts.Preferences.SaveScreens(id.Device, id.Music, id.Video, id.TV); err != nil {
		slog.Warn("saving the youtube screens", "err", err)
	}
}

func (s *screens) run(ctx context.Context) {
	s.mu.Lock()
	s.ctx = ctx
	s.stations = map[string]*station{}
	s.live = map[string]bool{}
	onDemand := s.opts.Preferences.Settings().YouTube.OnDemand
	for _, theme := range s.themes() {
		s.stations[theme] = newStation(ctx, theme, s.opts, s.tv)
	}
	s.mu.Unlock()
	slog.Info(
		"youtube lounge",
		"mode",
		map[bool]string{false: "always", true: "on demand"}[onDemand],
	)
	if onDemand {
		return
	}
	for _, theme := range s.themes() {
		s.start(theme, ctx)
	}
}

func (s *screens) wake(app string) {
	theme, ok := themes[app]
	if !ok {
		return
	}
	s.mu.Lock()
	st, ctx, live := s.stations[theme], s.ctx, s.live[theme]
	s.mu.Unlock()
	if st == nil {
		return
	}
	st.markAsked(app)
	if !live {
		lctx, cancel := context.WithCancel(ctx)
		s.start(theme, lctx)
		go s.idle(lctx, cancel, st)
		return
	}
	go st.report(st.state())
}

func (s *screens) start(theme string, ctx context.Context) {
	s.mu.Lock()
	st := s.stations[theme]
	s.live[theme] = true
	s.mu.Unlock()
	go func() {
		s.keep(ctx, st)
		s.mu.Lock()
		s.live[theme] = false
		s.mu.Unlock()
	}()
}

func (s *screens) idle(ctx context.Context, cancel context.CancelFunc, st *station) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if st.quiet(Idle) {
				slog.Info("youtube lounge let go", "theme", st.theme, "quiet for", Idle)
				cancel()
				return
			}
		}
	}
}

func (s *screens) keep(ctx context.Context, st *station) {
	delay := firstRetry
	for ctx.Err() == nil {
		err := s.bound(ctx, st)
		if err == nil {
			delay = firstRetry
			continue
		}
		if ctx.Err() == nil {
			slog.Warn("youtube lounge", "theme", st.theme, "err", err, "again in", delay)
			wait(ctx, delay)
			delay = min(2*delay, Retry)
		}
	}
}

func (s *screens) bound(ctx context.Context, st *station) error {
	theme := st.theme
	screen, err := s.issue(ctx, theme)
	if err != nil {
		return err
	}
	id := screen.ID

	token, err := LoungeToken(ctx, s.opts.HTTP, id)
	if err != nil {
		return fmt.Errorf("a lounge token: %w", err)
	}

	sess, err := Bind(ctx, s.opts.HTTP, s.opts.Long, screen, token)
	if err != nil {
		return fmt.Errorf("binding: %w", err)
	}
	slog.Info("youtube lounge bound", "theme", theme, "screen", id, "since asked", st.sinceAsked())
	st.bind(sess)
	st.touch()
	st.report(st.state())
	st.discovery()

	for ctx.Err() == nil {
		err := sess.Poll(ctx, func(m Message) {
			if m.Name == "noop" {
				return
			}
			slog.Debug(
				"youtube lounge in",
				"theme",
				theme,
				"aid",
				m.AID,
				"name",
				m.Name,
				"payload",
				string(m.Payload),
			)
			st.touch()
			st.handle(m)
		})
		if errors.Is(err, ErrExpired) || time.Now().After(token.Expires) {
			return nil
		}
		if errors.Is(err, ErrQuiet) {
			slog.Warn("youtube lounge poll went quiet", "theme", theme, "after", Quiet)
			continue
		}
		if err != nil && ctx.Err() == nil {
			return fmt.Errorf("polling: %w", err)
		}
	}
	return nil
}

func (s *screens) issue(ctx context.Context, theme string) (Screen, error) {
	s.mu.Lock()
	id := s.screenID(theme)
	device := s.id.Device
	s.mu.Unlock()

	if id == "" {
		fresh, err := NewScreenID(ctx, s.opts.HTTP)
		if err != nil {
			return Screen{}, fmt.Errorf("a screen id: %w", err)
		}
		s.setScreenID(theme, fresh)
		id = fresh
		slog.Info("youtube lounge screen issued", "theme", theme, "screen", id)
	}
	return Screen{
		ID:     id,
		Device: device,
		Name:   s.opts.Name,
		Theme:  theme,
		Brand:  s.opts.Model,
		Model:  s.opts.Model,
	}, nil
}

func (s *screens) pair(ctx context.Context, theme, code string) error {
	app, ok := appOf(theme)
	if !ok {
		return fmt.Errorf("youtube: no screen for theme %q", theme)
	}
	screen, err := s.issue(ctx, theme)
	if err != nil {
		return err
	}
	if err := RegisterPairingCode(ctx, s.opts.HTTP, screen, code); err != nil {
		return fmt.Errorf("registering a pairing code: %w", err)
	}
	slog.Info("youtube lounge paired", "theme", theme, "screen", screen.ID)
	s.wake(app)
	return nil
}

func appOf(theme string) (string, bool) {
	for app, t := range themes {
		if t == theme {
			return app, true
		}
	}
	return "", false
}

func wait(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

func uuid() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
