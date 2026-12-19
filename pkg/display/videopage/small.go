package videopage

import (
	"time"

	"github.com/ygelfand/libcountertop/pkg/display/geometry"
)

const (
	smallInset       = 0.03
	smallTakeOverFor = 5 * time.Second
)

type small struct {
	move    func(geometry.Rect)
	on      bool
	at      geometry.Rect
	from    geometry.Rect
	grabX   float32
	grabY   float32
	vw, vh  int
	percent int
}

type SmallWindowState struct {
	At               geometry.Rect
	ScreenW, ScreenH int
	Percent          int
}

func (p *Page) SmallWindowState() (SmallWindowState, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.small
	return SmallWindowState{At: s.at, ScreenW: s.vw, ScreenH: s.vh, Percent: s.percent}, s.on
}

func (p *Page) ShrinkInto(s SmallWindowState) {
	p.mu.Lock()
	p.small.at = s.At
	p.mu.Unlock()
	p.Shrink(s.ScreenW, s.ScreenH, s.Percent)
}

func (p *Page) TakeOverSmallWindow() {
	previous, ok := p.options.Shell.PreviousFloating(smallTakeOverFor).(*Page)
	if !ok || previous == p {
		return
	}
	state, _ := previous.SmallWindowState()
	p.ShrinkInto(state)
}

func (p *Page) FloatWith(move func(geometry.Rect)) {
	p.mu.Lock()
	p.small.move = move
	p.mu.Unlock()
}

func (p *Page) Shrinks() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.small.move != nil
}

func (p *Page) Shrink(vw, vh, percent int) {
	p.mu.Lock()
	if p.small.on || p.small.move == nil || percent <= 0 {
		p.mu.Unlock()
		return
	}
	p.small.on, p.shown, p.small.percent = true, false, percent
	at := p.fitSmall(vw, vh)
	hold := p.hold
	p.hold = nil
	move := p.small.move
	p.mu.Unlock()
	move(at)
	p.options.Shell.ShowFloating(p)
	hold.Release()
}

func (p *Page) Expand() {
	p.mu.Lock()
	if !p.small.on {
		p.mu.Unlock()
		return
	}
	p.small.on, p.shown = false, false
	move := p.small.move
	p.mu.Unlock()
	move(geometry.Rect{})
	p.options.Shell.StopFloating(p)
	p.Show()
}

func (p *Page) Leave() {
	p.mu.Lock()
	was := p.small.on
	p.small.on = false
	move := p.small.move
	p.mu.Unlock()
	if !was {
		return
	}
	move(geometry.Rect{})
	p.options.Shell.StopFloating(p)
	if p.options.Left != nil {
		p.options.Left()
	}
}

func (p *Page) SmallWindow(vw, vh, percent int) (geometry.Rect, bool) {
	p.mu.Lock()
	if !p.small.on {
		p.mu.Unlock()
		return geometry.Rect{}, false
	}
	if vw == p.small.vw && vh == p.small.vh && (percent <= 0 || percent == p.small.percent) {
		at := p.small.at
		p.mu.Unlock()
		return at, true
	}
	if percent > 0 {
		p.small.percent = percent
	}
	at := p.fitSmall(vw, vh)
	move := p.small.move
	p.mu.Unlock()
	move(at)
	return at, true
}

func (p *Page) StartWindowDrag(x, y float32) {
	p.mu.Lock()
	p.small.from, p.small.grabX, p.small.grabY = p.small.at, x, y
	p.mu.Unlock()
}

func (p *Page) DragWindow(x, y float32) {
	p.mu.Lock()
	if !p.small.on {
		p.mu.Unlock()
		return
	}
	at := p.small.from
	at.X += int(x - p.small.grabX)
	at.Y += int(y - p.small.grabY)
	at = inside(at, p.small.vw, p.small.vh)
	p.small.at = at
	move := p.small.move
	p.mu.Unlock()
	move(at)
	p.options.Shell.Redraw()
}

func (p *Page) refitSmall() {
	p.mu.Lock()
	if !p.small.on {
		p.mu.Unlock()
		return
	}
	at := p.fitSmall(p.small.vw, p.small.vh)
	move := p.small.move
	p.mu.Unlock()
	move(at)
	p.options.Shell.Redraw()
}

func (p *Page) fitSmall(vw, vh int) geometry.Rect {
	long := max(vw, vh)
	w := long * p.small.percent / 100
	h := w * 9 / 16
	if p.frameW > 0 && p.frameH > 0 {
		h = w * p.frameH / p.frameW
	}
	if h > vh/2 {
		w, h = w*(vh/2)/h, vh/2
	}
	at := p.small.at
	if at.W == 0 || at.H == 0 {
		inset := int(float64(long) * smallInset)
		at.X, at.Y = vw-w-inset, vh-h-inset
	}
	at.W, at.H = w, h
	at = inside(at, vw, vh)
	p.small.at, p.small.vw, p.small.vh = at, vw, vh
	return at
}

func inside(at geometry.Rect, vw, vh int) geometry.Rect {
	at.X = min(max(at.X, 0), max(vw-at.W, 0))
	at.Y = min(max(at.Y, 0), max(vh-at.H, 0))
	return at
}
