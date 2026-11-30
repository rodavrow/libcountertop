package twitch

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/ygelfand/libcountertop/pkg/runtime/safe"

	msg "github.com/ygelfand/libcountertop/pkg/say"
	setting "github.com/ygelfand/libcountertop/pkg/settings"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
	"github.com/ygelfand/libcountertop/pkg/settings/storage"
)

const (
	stale       = 3 * time.Minute
	gamesMost   = 60
	gameRows    = 4
	pictureMost = 8 << 20
)

type Status int

const (
	Ready Status = iota
	Signing
)

type Options struct {
	Settings storage.Section[schema.Twitch]
	Device   uint32
	HTTP     *http.Client
	Player   PlayerOptions
	Redraw   func()
}

type Service struct {
	o      Options
	client *Client
	player *Player
	knobs  *setting.Controls[schema.Twitch]
	pages  cursors

	renew sync.Mutex

	mu       sync.Mutex
	status   Status
	code     Code
	asking   bool
	problem  error
	stopSign context.CancelFunc
	home     *shelf[Hub]
	sections *shelf[Section]
	lists    map[string]*shelf[Item]
	rows     map[string]*shelf[Hub]
	seen     map[string]*shelf[Item]
	genres   map[string]*shelf[Category]
	children map[string]*shelf[Item]
	details  map[string]*shelf[Item]
	searches map[string]*shelf[Hub]
}

type shelf[T any] struct {
	items  []T
	total  int
	err    error
	at     time.Time
	busy   bool
	loaded bool
}

func New(o Options) *Service {
	s := &Service{o: o}
	s.client = &Client{
		HTTP:   o.HTTP,
		Device: s.device(),
		Token:  func() string { return s.o.Settings.Read().Access },
		Renew:  s.renewToken,
	}
	s.player = NewPlayer(o.Player, s.client, s.choices)
	s.player.stopped = func(Item) { s.played() }
	s.knobs = &setting.Controls[schema.Twitch]{
		Table:  NewTable(),
		Device: o.Device,
		Read:   o.Settings.Read,
		Save: func(st Setting, v string) error {
			if err := setting.Store(o.Settings, st, v); err != nil {
				return err
			}
			s.redraw()
			return nil
		},
	}
	s.clear()
	return s
}

func (s *Service) device() string {
	c := s.o.Settings.Read()
	if c.Device != "" {
		return c.Device
	}
	const letters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = letters[int(b[i])%len(letters)]
	}
	id := string(b)
	if err := s.o.Settings.Update(func(t *schema.Twitch) { t.Device = id }); err != nil {
		slog.Error("saving the twitch device id failed", "err", err)
	}
	return id
}

func (s *Service) choices() Choices {
	c := s.o.Settings.Read()
	return Choices{AdBlock: c.AdBlock, Chat: c.Chat, Points: c.Points, User: c.User}
}

func (s *Service) Name() string { return "twitch" }

func (s *Service) Settings() *setting.Controls[schema.Twitch] { return s.knobs }

func (s *Service) Entities() []esphome.Entity { return s.knobs.Entities() }

func (s *Service) Restore(c schema.Twitch) { s.knobs.PublishFrom(c) }

func (s *Service) Choose(name string, on bool) {
	if err := s.knobs.Change(name, setting.OnOff(on)); err != nil {
		slog.Error("saving a twitch choice failed", "setting", name, "err", err)
	}
}

func (s *Service) renewToken(ctx context.Context) error {
	s.renew.Lock()
	defer s.renew.Unlock()
	c := s.o.Settings.Read()
	if c.Refresh == "" {
		return ErrToken
	}
	l, err := s.client.RenewToken(ctx, c.Refresh)
	if err != nil {
		slog.Warn("twitch sign-in renewal", "err", err)
		if errors.Is(err, ErrToken) {
			s.forget()
		}
		return err
	}
	return s.o.Settings.Update(func(t *schema.Twitch) { t.Access, t.Refresh = l.Access, l.Refresh })
}

func (s *Service) clear() {
	s.home, s.sections = &shelf[Hub]{}, &shelf[Section]{}
	s.lists, s.children = map[string]*shelf[Item]{}, map[string]*shelf[Item]{}
	s.rows, s.seen = map[string]*shelf[Hub]{}, map[string]*shelf[Item]{}
	s.genres = map[string]*shelf[Category]{}
	s.details, s.searches = map[string]*shelf[Item]{}, map[string]*shelf[Hub]{}
}

func (s *Service) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

func (s *Service) SignedIn() bool { return s.o.Settings.Read().SignedIn() }

func (s *Service) User() string {
	c := s.o.Settings.Read()
	if c.Name != "" {
		return c.Name
	}
	return c.Login
}

func (s *Service) Open() {
	s.mu.Lock()
	old := func(at time.Time) bool { return time.Since(at) > stale }
	if old(s.home.at) && !s.home.busy {
		s.home = &shelf[Hub]{}
	}
	for k, v := range s.rows {
		if old(v.at) && !v.busy {
			delete(s.rows, k)
		}
	}
	for k, v := range s.lists {
		if old(v.at) && !v.busy {
			delete(s.lists, k)
		}
	}
	for k, v := range s.details {
		if (old(v.at) || v.err != nil) && !v.busy {
			delete(s.details, k)
		}
	}
	for k, v := range s.children {
		if (old(v.at) || v.err != nil) && !v.busy {
			delete(s.children, k)
		}
	}
	s.searches = map[string]*shelf[Hub]{}
	s.mu.Unlock()
}

func (s *Service) SignIn() {
	ctx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	if s.stopSign != nil {
		s.stopSign()
	}
	s.status, s.asking, s.problem, s.code, s.stopSign = Signing, true, nil, Code{}, cancel
	s.mu.Unlock()
	s.redraw()
	safe.Go("twitch sign-in", func() { s.signIn(ctx) })
}

func (s *Service) signIn(ctx context.Context) {
	code, err := s.client.Ask(ctx)
	if err != nil {
		s.signFailed(ctx, err)
		return
	}
	s.mu.Lock()
	s.code, s.asking = code, false
	s.mu.Unlock()
	s.redraw()
	l, err := s.client.Await(ctx, code)
	if err != nil {
		s.signFailed(ctx, err)
		return
	}
	if err := s.o.Settings.Update(func(t *schema.Twitch) {
		t.Access, t.Refresh, t.User, t.Login, t.Name = l.Access, l.Refresh, l.User, l.Login, l.Login
	}); err != nil {
		s.signFailed(ctx, err)
		return
	}
	s.mu.Lock()
	s.stopSign, s.status = nil, Ready
	s.clear()
	s.mu.Unlock()
	s.redraw()
}

func (s *Service) signFailed(ctx context.Context, err error) {
	if ctx.Err() != nil && !errors.Is(err, ErrExpired) {
		return
	}
	slog.Warn("twitch sign-in", "err", err)
	s.mu.Lock()
	s.asking, s.problem, s.code = false, err, Code{}
	s.mu.Unlock()
	s.redraw()
}

func (s *Service) Code() (Code, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.code, s.asking, s.problem
}

func (s *Service) CancelSignIn() {
	s.mu.Lock()
	if s.stopSign != nil {
		s.stopSign()
		s.stopSign = nil
	}
	s.status = Ready
	s.mu.Unlock()
	s.redraw()
}

func (s *Service) SignOut() {
	access := s.o.Settings.Read().Access
	if access != "" {
		safe.Go("twitch sign-out", func() {
			ctx, cancel := context.WithTimeout(context.Background(), callTime)
			defer cancel()
			_ = s.client.Revoke(ctx, access)
		})
	}
	s.forget()
}

func (s *Service) forget() {
	if err := s.o.Settings.Update(func(t *schema.Twitch) {
		t.Access, t.Refresh, t.User, t.Login, t.Name = "", "", "", "", ""
	}); err != nil {
		slog.Error("clearing the twitch sign-in failed", "err", err)
	}
	s.mu.Lock()
	s.status = Ready
	s.clear()
	s.mu.Unlock()
	s.redraw()
}

func (s *Service) Player() *Player { return s.player }

func (s *Service) Play(it Item, resume bool) error {
	from := time.Duration(0)
	if resume && it.Type == "vod" {
		s.player.stop(false)
		from = s.player.Resume(it)
	}
	if it.Type == "channel" {
		live, err := s.client.Live(context.Background(), it.Login)
		if err != nil {
			return err
		}
		it = live
	}
	return s.player.Play(it, from)
}

func (s *Service) Sections() ([]Section, bool, error) {
	var out []Section
	if s.SignedIn() {
		out = append(out, Section{Key: SectionFollowing, Title: msg.T("twitch.following"),
			Type: "show"})
	}
	out = append(out, Section{Key: SectionLive, Title: msg.T("twitch.browse"), Type: "movie"})
	return out, true, nil
}

func (s *Service) Home() ([]Hub, bool, error) {
	user := s.o.Settings.Read().User
	return load(s, func() *shelf[Hub] { return s.home },
		func(ctx context.Context) ([]Hub, int, error) {
			var rows []Hub
			if user != "" {
				items, _, err := s.client.Followed(ctx, user, "", pageSize)
				if err == nil && len(items) > 0 {
					rows = append(rows, Hub{Title: msg.T("twitch.row.followed"),
						Identifier: rowFollowed, Items: items, More: len(items) >= pageSize})
				}
			}
			more, err := s.browse(ctx)
			if err != nil && len(rows) == 0 {
				return nil, 0, err
			}
			return append(rows, more...), 0, nil
		})
}

func (s *Service) Rows(section string) ([]Hub, bool, error) {
	user := s.o.Settings.Read().User
	return load(s, func() *shelf[Hub] { return keyed(s.rows, section) },
		func(ctx context.Context) ([]Hub, int, error) {
			var rows []Hub
			if section == SectionFollowing {
				items, _, err := s.client.Followed(ctx, user, "", pageSize)
				if err != nil {
					return nil, 0, err
				}
				if len(items) > 0 {
					rows = append(rows, Hub{Title: msg.T("twitch.row.followed"),
						Identifier: rowFollowed, Items: items, More: len(items) >= pageSize})
				}
				return rows, 0, nil
			}
			rows, err := s.browse(ctx)
			return rows, 0, err
		})
}

func (s *Service) browse(ctx context.Context) ([]Hub, error) {
	items, _, err := s.client.TopStreams(ctx, "", "", pageSize)
	if err != nil {
		return nil, err
	}
	rows := []Hub{{Title: msg.T("twitch.row.top"), Identifier: rowTop, Items: items, More: true}}
	games, err := s.client.Games(ctx, gameRows)
	if err != nil {
		return rows, nil
	}
	found := make([][]Item, len(games))
	var wg sync.WaitGroup
	for i, g := range games {
		wg.Go(func() { found[i], _, _ = s.client.TopStreams(ctx, g.Genre, "", pageSize) })
	}
	wg.Wait()
	for i, g := range games {
		if len(found[i]) > 0 {
			rows = append(rows, Hub{Title: g.Title, Identifier: rowGame + "|" + g.Genre,
				Items: found[i], More: true})
		}
	}
	return rows, nil
}

func (s *Service) SeeAll(identifier string) ([]Item, bool, error) {
	user := s.o.Settings.Read().User
	return load(s, func() *shelf[Item] { return keyed(s.seen, identifier) },
		func(ctx context.Context) ([]Item, int, error) {
			kind, game, _ := strings.Cut(identifier, "|")
			var items []Item
			var err error
			switch kind {
			case rowFollowed:
				items, _, err = s.client.Followed(ctx, user, "", 100)
			default:
				items, _, err = s.client.TopStreams(ctx, game, "", 96)
			}
			return items, len(items), err
		})
}

func PageSize() int { return pageSize }

func (s *Service) Page(section string, q Query, n int) ([]Item, int, bool, error) {
	list := section + "|" + q.Genre
	key := list + "#" + strconv.Itoa(n)
	user := s.o.Settings.Read().User
	s.mu.Lock()
	for k, sh := range s.lists {
		if !strings.HasPrefix(k, list+"#") && !sh.busy {
			delete(s.lists, k)
		}
	}
	s.mu.Unlock()
	cur, ok := s.pages.get(list, n)
	if !ok {
		return nil, n * pageSize, false, nil
	}
	items, loaded, err := load(s, func() *shelf[Item] { return keyed(s.lists, key) },
		func(ctx context.Context) ([]Item, int, error) {
			var items []Item
			var next string
			var err error
			if section == SectionFollowing {
				items, next, err = s.client.Follows(ctx, user, cur, pageSize)
			} else {
				items, next, err = s.client.TopStreams(ctx, q.Genre, cur, pageSize)
			}
			total := n*pageSize + len(items)
			if next != "" {
				s.pages.put(list, n, next)
				total += pageSize
			}
			return items, total, err
		})
	s.mu.Lock()
	total := keyed(s.lists, key).total
	s.mu.Unlock()
	return items, total, loaded, err
}

func (s *Service) Random(section string, q Query, total int) (Item, error) {
	items, _, _, err := s.Page(section, q, 0)
	if err != nil {
		return Item{}, err
	}
	if len(items) == 0 {
		return Item{}, ErrEmpty
	}
	return items[int(time.Now().UnixNano())%len(items)], nil
}

func (s *Service) Sorts(string) ([]Sort, bool, error)     { return nil, true, nil }
func (s *Service) Letters(string) ([]Letter, bool, error) { return nil, true, nil }

func (s *Service) Categories(section string) ([]Category, bool, error) {
	if section != SectionLive {
		return nil, true, nil
	}
	return load(s, func() *shelf[Category] { return keyed(s.genres, section) },
		func(ctx context.Context) ([]Category, int, error) {
			cats, err := s.client.Games(ctx, gamesMost)
			return cats, len(cats), err
		})
}

func (s *Service) Children(id string) ([]Item, bool, error) {
	return load(s, func() *shelf[Item] { return keyed(s.children, id) },
		func(ctx context.Context) ([]Item, int, error) {
			kind, login, _ := strings.Cut(id, ":")
			if kind != "channel" {
				return nil, 0, nil
			}
			_, items, err := s.client.Channel(ctx, login)
			return items, len(items), err
		})
}

func (s *Service) Item(id string) (Item, bool, error) {
	if id == "" {
		return Item{}, false, nil
	}
	items, loaded, err := load(s, func() *shelf[Item] { return keyed(s.details, id) },
		func(ctx context.Context) ([]Item, int, error) {
			kind, key, _ := strings.Cut(id, ":")
			var it Item
			var err error
			switch kind {
			case "live":
				it, err = s.client.Live(ctx, key)
			case "vod":
				it, err = s.client.Video(ctx, key)
			default:
				it, _, err = s.client.Channel(ctx, key)
			}
			return []Item{it}, 1, err
		})
	if len(items) == 0 {
		return Item{}, loaded, err
	}
	it := items[0]
	if it.Type == "vod" {
		it.Offset = s.player.Resume(it)
	}
	return it, loaded, err
}

func (s *Service) Search(q string) ([]Hub, bool, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil, true, nil
	}
	return load(s, func() *shelf[Hub] { return keyed(s.searches, strings.ToLower(q)) },
		func(ctx context.Context) ([]Hub, int, error) {
			items, err := s.client.Search(ctx, q)
			if err != nil || len(items) == 0 {
				return nil, 0, err
			}
			return []Hub{{Title: msg.T("twitch.search.channels"), Items: items}}, 0, nil
		})
}

// Twitch's CDN sizes images in the URL.
func (s *Service) Picture(path string, _, _ int) string { return path }

func (s *Service) Tinted(path, _ string, w, h int) string { return s.Picture(path, w, h) }

func (s *Service) Fetch(ctx context.Context, picture string) ([]byte, error) {
	if !strings.HasPrefix(picture, "https://") {
		return nil, ErrEmpty
	}
	req, err := newGet(ctx, picture)
	if err != nil {
		return nil, err
	}
	res, err := s.client.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		return nil, ErrEmpty
	}
	return readMost(res, pictureMost)
}

func (s *Service) SetWatched(Item, bool) error      { return nil }
func (s *Service) SetSubtitle(Item, Subtitle) error { return nil }
func (s *Service) LibraryRefreshing(string) bool    { return false }
func (s *Service) HomeRefreshing() bool             { return s.refreshing(s.home) }
func (s *Service) RefreshLibrary(section string)    { s.forgetRows(section) }
func (s *Service) RefreshHome()                     { s.forgetHome() }

func (s *Service) refreshing(sh *shelf[Hub]) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return sh.busy && sh.loaded
}

func (s *Service) forgetHome() {
	s.mu.Lock()
	if !s.home.busy {
		s.home.at = time.Time{}
	}
	s.mu.Unlock()
	s.redraw()
}

func (s *Service) forgetRows(section string) {
	s.mu.Lock()
	if sh := s.rows[section]; sh != nil && !sh.busy {
		sh.at = time.Time{}
	}
	for k, sh := range s.lists {
		if strings.HasPrefix(k, section+"|") && !sh.busy {
			sh.at = time.Time{}
		}
	}
	s.mu.Unlock()
	s.redraw()
}

func (s *Service) played() {
	s.mu.Lock()
	for _, sh := range s.details {
		if !sh.busy {
			sh.at = time.Time{}
		}
	}
	s.mu.Unlock()
	s.redraw()
}

func keyed[T any](m map[string]*shelf[T], k string) *shelf[T] {
	sh := m[k]
	if sh == nil {
		sh = &shelf[T]{}
		m[k] = sh
	}
	return sh
}

func load[T any](
	s *Service,
	which func() *shelf[T],
	get func(context.Context) ([]T, int, error),
) ([]T, bool, error) {
	s.mu.Lock()
	sh := which()
	due := !sh.busy && (!sh.loaded || sh.at.IsZero())
	if due {
		sh.busy = true
	}
	items, loaded, err := sh.items, sh.loaded, sh.err
	s.mu.Unlock()
	if due {
		safe.Go("twitch load", func() {
			ctx, cancel := context.WithTimeout(context.Background(), 3*callTime)
			defer cancel()
			got, total, err := get(ctx)
			s.mu.Lock()
			if err == nil || !sh.loaded {
				sh.items, sh.total = got, total
			}
			sh.err, sh.loaded, sh.busy, sh.at = err, true, false, time.Now()
			s.mu.Unlock()
			if err != nil {
				slog.Warn("twitch load", "err", err)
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
