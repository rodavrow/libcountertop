package webapp

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"image"
	"log/slog"
	"net/url"
	"sync"
	"time"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/compositor"
	backend "github.com/ygelfand/libcountertop/pkg/display/gogui"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/display/ui"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/media/cast/engine"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
	"github.com/ygelfand/libcountertop/pkg/runtime/service"
	"github.com/ygelfand/libcountertop/pkg/say"
)

//go:embed keyboard.js
var keyboardScript string

const (
	focus      = "countertopKeyboard"
	retryFirst = 5 * time.Second
	retryMost  = time.Minute
)

type pageOptions struct {
	Engine *engine.Host
	Home   func() (*url.URL, error)
	Scale  func() int
	Redraw func()
}

// page shows one web page from the engine and passes touches and typing to it. It is the
// dashboard view's approach without the Home Assistant sign-in.
type page struct {
	o    pageOptions
	live *backend.Live

	mu       sync.Mutex
	stop     context.CancelFunc
	tab      *engine.Page
	home     *url.URL
	w, h     int
	down     bool
	field    bool
	pictured bool
	failed   bool
	healing  bool
	wait     time.Duration
	retry    *time.Timer
}

func newPage(o pageOptions) *page {
	return &page{o: o, live: backend.NewLive("webapp")}
}

// Set opens the page when on and closes it, freeing the engine's memory, when off.
func (p *page) Set(on bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case on && p.stop == nil:
		ctx, stop := context.WithCancel(context.Background())
		p.stop = stop
		safe.Go("web app page", func() { _ = service.Keep(ctx, "web app page", p.session) })
	case !on && p.stop != nil:
		p.stop()
		p.stop = nil
	}
}

func (p *page) Retry() {
	p.mu.Lock()
	tab, home, failed := p.tab, p.home, p.failed
	if failed {
		p.wait = 0
		p.stopRetry()
	}
	p.mu.Unlock()
	if failed && tab != nil && home != nil {
		_ = tab.Navigate(home.String())
	}
}

func (p *page) scale() float64 {
	if p.o.Scale == nil || p.o.Scale() <= 0 {
		return 1
	}
	return float64(p.o.Scale()) / 100
}

func (p *page) session(ctx context.Context) error {
	home, err := p.o.Home()
	if err != nil {
		return err
	}
	tab, err := p.o.Engine.Open(ctx, "webapp")
	if err != nil {
		return err
	}
	defer func() { _ = tab.Close() }()
	defer tab.Events.Listen(func(e engine.Event) { p.event(tab, e) })()
	defer tab.Window.Frames.Listen(p.frame)()
	for _, call := range []struct {
		method string
		params any
	}{
		{"Runtime.enable", nil},
		{"Page.enable", nil},
		{"Runtime.addBinding", map[string]any{"name": focus}},
		{"Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": keyboardScript}},
		{"Emulation.setFocusEmulationEnabled", map[string]any{"enabled": true}},
	} {
		if err := tab.Call(call.method, call.params); err != nil {
			return err
		}
	}
	p.mu.Lock()
	p.tab, p.home = tab, home
	w, h := p.w, p.h
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		if p.tab == tab {
			p.tab, p.home, p.pictured, p.failed, p.healing, p.wait = nil, nil, false, false, false, 0
			p.field = false
			p.stopRetry()
		}
		p.mu.Unlock()
	}()
	if w > 0 && h > 0 {
		tab.Window.Resize(w, h)
	}
	tab.Window.SetScale(p.scale())
	if err := tab.Navigate(home.String()); err != nil {
		return err
	}
	select {
	case <-tab.Done():
		return errors.New("webapp: the page closed")
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (p *page) event(tab *engine.Page, e engine.Event) {
	switch e.Method {
	case "Page.frameNavigated":
		p.navigated(tab, e.Params)
	case "Runtime.bindingCalled":
		var call struct {
			Name    string `json:"name"`
			Payload string `json:"payload"`
		}
		if json.Unmarshal(e.Params, &call) == nil && call.Name == focus {
			p.typing(call.Payload == "1")
		}
	}
}

func (p *page) navigated(tab *engine.Page, raw json.RawMessage) {
	var nav struct {
		Frame struct {
			ParentID    string `json:"parentId"`
			URL         string `json:"url"`
			Unreachable string `json:"unreachableUrl"`
		} `json:"frame"`
	}
	if json.Unmarshal(raw, &nav) != nil || nav.Frame.ParentID != "" {
		return
	}
	p.typing(false)
	p.mu.Lock()
	home := p.home
	p.stopRetry()
	if nav.Frame.Unreachable == "" {
		p.healing, p.wait = p.failed, 0
		p.mu.Unlock()
		if home != nil && !inside(home, nav.Frame.URL) {
			slog.Info("the web app went back home from another site", "url", nav.Frame.URL)
			_ = tab.Navigate(home.String())
		}
		return
	}
	p.failed, p.healing = true, false
	wait := max(p.wait, retryFirst)
	p.wait = min(wait*2, retryMost)
	p.retry = time.AfterFunc(wait, func() { p.again(tab) })
	p.mu.Unlock()
	slog.Warn("the web app page did not load", "url", nav.Frame.Unreachable, "retry", wait)
	p.redraw()
}

func (p *page) again(tab *engine.Page) {
	p.mu.Lock()
	current, home := p.tab == tab, p.home
	p.mu.Unlock()
	if current && home != nil {
		_ = tab.Navigate(home.String())
	}
}

func (p *page) stopRetry() {
	if p.retry != nil {
		p.retry.Stop()
		p.retry = nil
	}
}

func (p *page) frame(f compositor.Frame) {
	p.mu.Lock()
	healed := p.healing
	if healed {
		p.failed, p.healing = false, false
	}
	p.mu.Unlock()
	damage := f.Damage
	if healed {
		damage = []image.Rectangle{image.Rect(0, 0, f.Width, f.Height)}
	}
	for _, r := range damage {
		if !r.Empty() {
			p.live.WriteBGRA(f.Width, f.Height, r, f.Pixels, f.Stride)
		}
	}
	p.mu.Lock()
	p.pictured = true
	p.mu.Unlock()
	p.redraw()
}

func (p *page) redraw() {
	if p.o.Redraw != nil {
		p.o.Redraw()
	}
}

// Draw shows the page in at, or a note while it loads or when it can't be reached.
func (p *page) Draw(at ui.Rect) gogui.View {
	p.fit(at)
	cfg := gogui.ContainerCfg{
		ID:      "webapp-page",
		Sizing:  gogui.FixedFixed,
		Width:   float32(at.W),
		Height:  float32(at.H),
		Padding: gogui.NoPadding,
	}
	p.mu.Lock()
	pictured, failed := p.pictured, p.failed
	p.mu.Unlock()
	if pictured && !failed {
		cfg.OnMouseDown = p.touched(at, true)
		cfg.OnMouseUp = p.touched(at, false)
		cfg.OnMouseMove = func(e gogui.EventCtx) {
			if p.pressed() {
				p.touch(e, at, true)
				e.Consume()
			}
		}
		cfg.Content = []gogui.View{gogui.Image(
			gogui.ImageCfg{Src: p.live.Src(), Width: float32(at.W), Height: float32(at.H)},
		)}
		return gogui.Column(cfg)
	}
	feed := shell.Feed{Glyph: gogui.IconGlobe, Note: say.T("webapp.loading")}
	if failed {
		feed.Note = say.T("webapp.unreachable")
		cfg.OnClick = func(e gogui.EventCtx) {
			p.Retry()
			e.Consume()
		}
	}
	return note(cfg, feed)
}

// note centres a glyph and a line of text in cfg.
func note(cfg gogui.ContainerCfg, note shell.Feed) gogui.View {
	cfg.HAlign, cfg.VAlign = gogui.HAlignCenter, gogui.VAlignMiddle
	cfg.Spacing = gogui.SpacingLarge
	cfg.Color = gogui.CurrentTheme().Cfg.ColorBackground
	cfg.Content = widgets.FeedNote(note)
	return gogui.Column(cfg)
}

func (p *page) fit(at ui.Rect) {
	p.mu.Lock()
	tab := p.tab
	changed := at.W != p.w || at.H != p.h
	p.w, p.h = at.W, at.H
	p.mu.Unlock()
	if tab != nil && changed && at.W > 0 && at.H > 0 {
		tab.Window.Resize(at.W, at.H)
	}
}

func (p *page) touched(at ui.Rect, down bool) func(gogui.EventCtx) {
	return func(e gogui.EventCtx) {
		p.touch(e, at, down)
		e.Consume()
	}
}

func (p *page) pressed() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.down
}

func (p *page) touch(e gogui.EventCtx, at ui.Rect, down bool) {
	p.mu.Lock()
	was := p.down
	p.down = down
	tab := p.tab
	p.mu.Unlock()
	if tab == nil || e.Event == nil || at.W == 0 || at.H == 0 {
		return
	}
	w, h := tab.Window.Size()
	s := e.Layout.Shape
	x := float64(e.Event.MouseX-s.X) * float64(w) / float64(at.W)
	y := float64(e.Event.MouseY-s.Y) * float64(h) / float64(at.H)
	switch {
	case down && !was:
		tab.Window.TouchDown(0, x, y)
	case down:
		tab.Window.TouchMotion(0, x, y)
	case was:
		tab.Window.TouchUp(0)
	}
}
