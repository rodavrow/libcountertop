package jellyfin

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	mrand "math/rand/v2"
	"net/http"
	"strconv"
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
	stale      = 5 * time.Minute
	pageSize   = 60
	pageWindow = 3
	callTime   = 20 * time.Second
)

type Status int

const (
	SignedOut Status = iota
	Signing
	Connecting
	Ready
	Refused
	Unreachable
	NoServer
)

type Options struct {
	Settings storage.Section[schema.Jellyfin]
	Identity Identity
	Device   uint32
	HTTP     *http.Client
	Player   PlayerOptions
	Redraw   func()
}

type Service struct {
	o      Options
	player *Player
	knobs  *setting.Controls[schema.Jellyfin]

	mu        sync.Mutex
	status    Status
	code      Code
	asking    bool
	problem   error
	stopSign  context.CancelFunc
	library   *Library
	connected bool
	subtitles map[string]string
	home      *shelf[Hub]
	sections  *shelf[Section]
	pages     map[pageKey]*shelf[Item]
	rows      map[string]*shelf[Hub]
	seen      map[string]*shelf[Item]
	sorts     map[string]*shelf[Sort]
	letters   map[string]*shelf[Letter]
	genres    map[string]*shelf[Category]
	children  map[string]*shelf[Item]
	details   map[string]*shelf[Item]
	searches  map[string]*shelf[Hub]
}

type pageKey struct {
	list string
	n    int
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
	s := &Service{o: o, subtitles: map[string]string{}}
	s.player = NewPlayer(o.Player)
	s.player.stopped = s.played
	s.knobs = &setting.Controls[schema.Jellyfin]{
		Table:  NewTable(),
		Device: o.Device,
		Read:   o.Settings.Read,
		Save:   s.save,
	}
	s.clear()
	return s
}

func (s *Service) Name() string { return "jellyfin" }

func (s *Service) Settings() *setting.Controls[schema.Jellyfin] { return s.knobs }

func (s *Service) Entities() []esphome.Entity { return s.knobs.Entities() }

func (s *Service) Restore(c schema.Jellyfin) { s.knobs.PublishFrom(c) }

// save changes the server address; a different server means signing in again.
func (s *Service) save(st Setting, v string) error {
	before := s.o.Settings.Read().Server
	if err := setting.Store(s.o.Settings, st, v); err != nil {
		return err
	}
	if sameServer(s.o.Settings.Read().Server, before) {
		return nil
	}
	s.forget()
	return nil
}

// sameServer tells two typed addresses apart only when they reach different servers, so
// "host:8096" and "http://host:8096/" keep the sign-in.
func sameServer(a, b string) bool {
	x, errA := Base(a)
	y, errB := Base(b)
	if errA != nil || errB != nil {
		return strings.TrimSpace(a) == strings.TrimSpace(b)
	}
	return strings.EqualFold(x, y)
}

func (s *Service) clear() {
	s.home, s.sections = &shelf[Hub]{}, &shelf[Section]{}
	s.pages, s.children = map[pageKey]*shelf[Item]{}, map[string]*shelf[Item]{}
	s.rows, s.seen = map[string]*shelf[Hub]{}, map[string]*shelf[Item]{}
	s.sorts, s.letters = map[string]*shelf[Sort]{}, map[string]*shelf[Letter]{}
	s.genres = map[string]*shelf[Category]{}
	s.details, s.searches = map[string]*shelf[Item]{}, map[string]*shelf[Hub]{}
}

func (s *Service) id() Identity {
	id := s.o.Identity
	c := s.o.Settings.Read()
	if c.Device == "" {
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		c.Device = hex.EncodeToString(b)
		if err := s.o.Settings.Update(
			func(j *schema.Jellyfin) { j.Device = c.Device },
		); err != nil {
			slog.Error("saving the jellyfin device id failed", "err", err)
		}
	}
	id.Device = c.Device
	return id
}

func (s *Service) server(c schema.Jellyfin) (Server, error) {
	base, err := Base(c.Server)
	if err != nil {
		return Server{}, err
	}
	return Server{ID: s.id(), HTTP: s.o.HTTP, Base: base, Token: c.Token}, nil
}

func (s *Service) Status() Status {
	if strings.TrimSpace(s.o.Settings.Read().Server) == "" {
		return NoServer
	}
	s.mu.Lock()
	st := s.status
	s.mu.Unlock()
	return st
}

func (s *Service) Problem() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.problem
}

// User is the signed-in Jellyfin user's name.
func (s *Service) User() string { return s.o.Settings.Read().Name }

// ServerAddress is the address typed in settings.
func (s *Service) ServerAddress() string { return s.o.Settings.Read().Server }

func (s *Service) Open() {
	c := s.o.Settings.Read()
	s.mu.Lock()
	switch {
	case strings.TrimSpace(c.Server) == "":
		s.mu.Unlock()
		return
	case !c.SignedIn():
		if s.status != Signing {
			s.status = SignedOut
		}
		s.mu.Unlock()
		return
	case s.connected:
		s.dropStaleLocked()
		s.mu.Unlock()
		return
	case s.status == Connecting:
		s.mu.Unlock()
		return
	}
	s.status = Connecting
	s.mu.Unlock()
	safe.Go("jellyfin connect", s.connect)
}

func (s *Service) dropStaleLocked() {
	old := func(at time.Time) bool { return time.Since(at) > stale }
	if old(s.home.at) && !s.home.busy {
		s.home = &shelf[Hub]{}
	}
	for k, v := range s.pages {
		if old(v.at) && !v.busy {
			delete(s.pages, k)
		}
	}
	for k, v := range s.rows {
		if old(v.at) && !v.busy {
			delete(s.rows, k)
		}
	}
	for k, v := range s.seen {
		if old(v.at) && !v.busy {
			delete(s.seen, k)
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
}

func (s *Service) connect() {
	ctx, cancel := context.WithTimeout(context.Background(), callTime)
	defer cancel()
	c := s.o.Settings.Read()
	srv, err := s.server(c)
	var name string
	if err == nil {
		name, err = srv.Check(ctx)
	}
	s.mu.Lock()
	switch {
	case errors.Is(err, ErrToken):
		s.status, s.problem, s.connected = Refused, err, false
	case err != nil:
		s.status, s.problem, s.connected = Unreachable, err, false
	default:
		s.status, s.problem, s.connected = Ready, nil, true
		s.library = &Library{Server: srv, User: c.User}
		s.clear()
	}
	s.mu.Unlock()
	if err != nil {
		slog.Warn("jellyfin connect", "server", srv.Base, "err", err)
	} else if name != "" && name != c.Name {
		if e := s.o.Settings.Update(func(j *schema.Jellyfin) { j.Name = name }); e != nil {
			slog.Error("saving the jellyfin user failed", "err", e)
		}
	}
	s.redraw()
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
	safe.Go("jellyfin sign-in", func() { s.signIn(ctx) })
}

func (s *Service) signIn(ctx context.Context) {
	c := s.o.Settings.Read()
	c.Token = ""
	srv, err := s.server(c)
	if err != nil {
		s.signFailed(ctx, err)
		return
	}
	code, err := srv.Ask(ctx)
	if err != nil {
		s.signFailed(ctx, err)
		return
	}
	s.mu.Lock()
	s.code, s.asking = code, false
	s.mu.Unlock()
	s.redraw()
	login, err := srv.Await(ctx, code)
	if err != nil {
		s.signFailed(ctx, err)
		return
	}
	if err := s.o.Settings.Update(func(j *schema.Jellyfin) {
		j.Token, j.User, j.Name = login.Token, login.User, login.Name
	}); err != nil {
		s.signFailed(ctx, err)
		return
	}
	s.mu.Lock()
	s.stopSign, s.status, s.connected = nil, Connecting, false
	s.mu.Unlock()
	s.redraw()
	s.connect()
}

func (s *Service) signFailed(ctx context.Context, err error) {
	if ctx.Err() != nil && !errors.Is(err, ErrExpired) {
		return
	}
	slog.Warn("jellyfin sign-in", "err", err)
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
	if s.status == Signing {
		s.status = SignedOut
	}
	s.mu.Unlock()
	s.redraw()
}

func (s *Service) SignOut() {
	if lib := s.Library(); lib != nil {
		safe.Go("jellyfin sign-out", func() {
			ctx, cancel := context.WithTimeout(context.Background(), callTime)
			defer cancel()
			if err := lib.Forget(ctx); err != nil {
				slog.Warn("jellyfin sign-out", "err", err)
			}
		})
	}
	s.forget()
}

func (s *Service) forget() {
	s.player.Stop()
	if err := s.o.Settings.Update(func(j *schema.Jellyfin) {
		j.Token, j.User, j.Name = "", "", ""
	}); err != nil {
		slog.Error("clearing the jellyfin sign-in failed", "err", err)
	}
	s.mu.Lock()
	if s.stopSign != nil {
		s.stopSign()
		s.stopSign = nil
	}
	s.status, s.library, s.connected, s.problem = SignedOut, nil, false, nil
	s.subtitles = map[string]string{}
	s.clear()
	s.mu.Unlock()
	s.redraw()
}

func (s *Service) Library() *Library {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.library
}

func (s *Service) Player() *Player { return s.player }

func (s *Service) Play(it Item, resume bool) error {
	lib := s.Library()
	if lib == nil {
		return ErrNoServer
	}
	from := time.Duration(0)
	if resume {
		from = it.Offset
	}
	return s.player.Play(lib, it, from, subtitleIndex(s.subtitle(it)))
}

// subtitle is the subtitle picked for an item on this panel, or the file's default.
func (s *Service) subtitle(it Item) string {
	s.mu.Lock()
	id, picked := s.subtitles[it.RatingKey]
	s.mu.Unlock()
	if picked {
		return id
	}
	// Subtitles stay off until picked here: they are burnt in, which forces a transcode.
	return ""
}

func (s *Service) Home() ([]Hub, bool, error) {
	return load(
		s,
		func() *shelf[Hub] { return s.home },
		func(ctx context.Context, l *Library) ([]Hub, int, error) {
			began := time.Now()
			rows, err := l.Promoted(ctx)
			slog.Debug("jellyfin home rows", "took", time.Since(began), "rows", rowCounts(rows),
				"err", err)
			return rows, 0, err
		},
	)
}

func rowCounts(hs []Hub) string {
	parts := make([]string, 0, len(hs))
	for _, h := range hs {
		parts = append(parts, h.Title+"="+strconv.Itoa(len(h.Items)))
	}
	return strings.Join(parts, ", ")
}

func (s *Service) Sections() ([]Section, bool, error) {
	return load(
		s,
		func() *shelf[Section] { return s.sections },
		func(ctx context.Context, l *Library) ([]Section, int, error) {
			all, err := l.Sections(ctx)
			return all, 0, err
		},
	)
}

func PageSize() int { return pageSize }

func (s *Service) Page(section string, q Query, n int) ([]Item, int, bool, error) {
	k := pageKey{
		list: section + "|" + q.Sort + "|" + strconv.FormatBool(q.Unwatched) + "|" + q.Genre, n: n,
	}
	s.mu.Lock()
	for o, sh := range s.pages {
		far := n > 0 && o.n > 0 && (o.n < n-pageWindow || o.n > n+pageWindow)
		if !sh.busy && (o.list != k.list || far) {
			delete(s.pages, o)
		}
	}
	sh := s.pages[k]
	if sh == nil {
		sh = &shelf[Item]{}
		s.pages[k] = sh
	}
	s.mu.Unlock()
	items, loaded, err := load(
		s,
		func() *shelf[Item] { return sh },
		func(ctx context.Context, l *Library) ([]Item, int, error) {
			return l.Items(ctx, section, q, n*pageSize, pageSize)
		},
	)
	s.mu.Lock()
	total := sh.total
	s.mu.Unlock()
	return items, total, loaded, err
}

func (s *Service) Random(section string, q Query, total int) (Item, error) {
	lib := s.Library()
	if lib == nil {
		return Item{}, ErrNoServer
	}
	if total <= 0 {
		return Item{}, ErrEmpty
	}
	ctx, cancel := context.WithTimeout(context.Background(), callTime)
	defer cancel()
	items, _, err := lib.Items(ctx, section, q, mrand.IntN(total), 1)
	if err != nil {
		return Item{}, err
	}
	if len(items) == 0 {
		return Item{}, ErrEmpty
	}
	return items[0], nil
}

func (s *Service) Rows(section string) ([]Hub, bool, error) {
	return load(
		s,
		func() *shelf[Hub] { return keyed(s.rows, section) },
		func(ctx context.Context, l *Library) ([]Hub, int, error) {
			rows, err := l.SectionHubs(ctx, section)
			return rows, 0, err
		},
	)
}

func (s *Service) SeeAll(identifier string) ([]Item, bool, error) {
	return load(
		s,
		func() *shelf[Item] { return keyed(s.seen, identifier) },
		func(ctx context.Context, l *Library) ([]Item, int, error) {
			items, err := l.HubItems(ctx, identifier)
			return items, len(items), err
		},
	)
}

func (s *Service) Sorts(section string) ([]Sort, bool, error) {
	return load(
		s,
		func() *shelf[Sort] { return keyed(s.sorts, section) },
		func(ctx context.Context, l *Library) ([]Sort, int, error) {
			sorts, err := l.Sorts(ctx, section)
			return sorts, len(sorts), err
		},
	)
}

func (s *Service) Categories(section string) ([]Category, bool, error) {
	return load(
		s,
		func() *shelf[Category] { return keyed(s.genres, section) },
		func(ctx context.Context, l *Library) ([]Category, int, error) {
			cats, err := l.Categories(ctx, section)
			return cats, len(cats), err
		},
	)
}

func (s *Service) Tinted(path, blend string, w, h int) string {
	lib := s.Library()
	if lib == nil {
		return ""
	}
	return lib.Tinted(path, blend, w, h)
}

func (s *Service) Letters(section string) ([]Letter, bool, error) {
	return load(
		s,
		func() *shelf[Letter] { return keyed(s.letters, section) },
		func(ctx context.Context, l *Library) ([]Letter, int, error) {
			letters, err := l.Letters(ctx, section)
			return letters, len(letters), err
		},
	)
}

func (s *Service) Children(id string) ([]Item, bool, error) {
	return load(
		s,
		func() *shelf[Item] { return keyed(s.children, id) },
		func(ctx context.Context, l *Library) ([]Item, int, error) {
			items, err := l.Children(ctx, id)
			return items, len(items), err
		},
	)
}

func (s *Service) Item(id string) (Item, bool, error) {
	if id == "" {
		return Item{}, false, nil
	}
	items, loaded, err := load(
		s,
		func() *shelf[Item] { return keyed(s.details, id) },
		func(ctx context.Context, l *Library) ([]Item, int, error) {
			it, err := l.Item(ctx, id)
			return []Item{it}, 1, err
		},
	)
	if len(items) == 0 {
		return Item{}, loaded, err
	}
	return s.picked(items[0]), loaded, err
}

// picked marks the subtitle chosen on this panel, which Jellyfin doesn't store.
func (s *Service) picked(it Item) Item {
	s.mu.Lock()
	id, ok := s.subtitles[it.RatingKey]
	s.mu.Unlock()
	if !ok || len(it.Subtitles) == 0 {
		return it
	}
	subs := make([]Subtitle, len(it.Subtitles))
	for i, sub := range it.Subtitles {
		sub.Selected = sub.ID == id
		subs[i] = sub
	}
	it.Subtitles = subs
	return it
}

func (s *Service) Search(q string) ([]Hub, bool, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil, true, nil
	}
	return load(
		s,
		func() *shelf[Hub] { return keyed(s.searches, strings.ToLower(q)) },
		func(ctx context.Context, l *Library) ([]Hub, int, error) {
			hubs, err := l.Search(ctx, q)
			return hubs, 0, err
		},
	)
}

func (s *Service) Picture(path string, w, h int) string {
	lib := s.Library()
	if lib == nil {
		return ""
	}
	return lib.Picture(path, w, h)
}

func (s *Service) Fetch(ctx context.Context, picture string) ([]byte, error) {
	lib := s.Library()
	if lib == nil {
		return nil, ErrNoServer
	}
	return lib.fetch(ctx, picture)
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
	get func(context.Context, *Library) ([]T, int, error),
) ([]T, bool, error) {
	s.mu.Lock()
	sh := which()
	lib := s.library
	due := lib != nil && !sh.busy && (!sh.loaded || sh.at.IsZero())
	if due {
		sh.busy = true
	}
	items, loaded, err := sh.items, sh.loaded, sh.err
	s.mu.Unlock()
	if due {
		safe.Go("jellyfin load", func() {
			ctx, cancel := context.WithTimeout(context.Background(), callTime)
			defer cancel()
			got, total, err := get(ctx, lib)
			s.mu.Lock()
			if err == nil || !sh.loaded {
				sh.items, sh.total = got, total
			}
			sh.err, sh.loaded, sh.busy, sh.at = err, true, false, time.Now()
			if errors.Is(err, ErrToken) {
				s.status, s.problem, s.connected = Refused, err, false
			}
			s.mu.Unlock()
			if err != nil {
				slog.Warn("jellyfin load", "err", err)
			}
			s.redraw()
		})
	}
	return items, loaded, err
}

func (s *Service) SetWatched(it Item, watched bool) error {
	lib := s.Library()
	if lib == nil {
		return ErrNoServer
	}
	ctx, cancel := context.WithTimeout(context.Background(), callTime)
	defer cancel()
	if err := lib.SetWatched(ctx, it, watched); err != nil {
		return err
	}
	s.mu.Lock()
	if !s.home.busy {
		s.home.at = time.Time{}
	}
	for _, sh := range s.rows {
		if !sh.busy {
			sh.at = time.Time{}
		}
	}
	for _, sh := range s.pages {
		if !sh.busy {
			sh.at = time.Time{}
		}
	}
	for _, sh := range s.children {
		if !sh.busy {
			sh.at = time.Time{}
		}
	}
	if sh := s.details[it.RatingKey]; sh != nil && !sh.busy {
		sh.at = time.Time{}
	}
	s.mu.Unlock()
	s.redraw()
	return nil
}

// played reloads what shows progress once a title stops: the home rows, the library rows,
// the title itself and its season.
func (s *Service) played(it Item) {
	s.mu.Lock()
	if !s.home.busy {
		s.home.at = time.Time{}
	}
	for _, sh := range s.rows {
		if !sh.busy {
			sh.at = time.Time{}
		}
	}
	for _, sh := range s.seen {
		if !sh.busy {
			sh.at = time.Time{}
		}
	}
	for _, sh := range s.children {
		if !sh.busy {
			sh.at = time.Time{}
		}
	}
	if sh := s.details[it.RatingKey]; sh != nil && !sh.busy {
		sh.at = time.Time{}
	}
	s.mu.Unlock()
	s.redraw()
}

// SetSubtitle remembers the subtitle for the next play; an empty ID turns them off.
func (s *Service) SetSubtitle(it Item, sub Subtitle) error {
	s.mu.Lock()
	s.subtitles[it.RatingKey] = sub.ID
	s.mu.Unlock()
	s.redraw()
	return nil
}

func (s *Service) RefreshHome() {
	s.mu.Lock()
	if !s.home.busy {
		s.home.at = time.Time{}
	}
	s.mu.Unlock()
	s.redraw()
}

func (s *Service) HomeRefreshing() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.home.busy && s.home.loaded
}

func (s *Service) RefreshLibrary(section string) {
	s.mu.Lock()
	if sh := s.rows[section]; sh != nil && !sh.busy {
		sh.at = time.Time{}
	}
	for k, sh := range s.pages {
		if strings.HasPrefix(k.list, section+"|") && !sh.busy {
			sh.at = time.Time{}
		}
	}
	s.mu.Unlock()
	s.redraw()
}

func (s *Service) LibraryRefreshing(section string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sh := s.rows[section]; sh != nil && sh.busy && sh.loaded {
		return true
	}
	for k, sh := range s.pages {
		if strings.HasPrefix(k.list, section+"|") && sh.busy && sh.loaded {
			return true
		}
	}
	return false
}

func (s *Service) redraw() {
	if s.o.Redraw != nil {
		s.o.Redraw()
	}
}
