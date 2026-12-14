// Package turndial is a ring the finger turns to set a value: one turn is PerTurn steps,
// and turning on past the top carries into the next turn.
package turndial

import (
	"math"
	"sync"

	"github.com/go-gui-org/go-glyph"
	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/clockview"
	"github.com/ygelfand/libcountertop/pkg/display/theme"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
)

// Dial holds a value set by turning. Least and Most bound it; with Wrap it goes round
// from one to the other, as a time of day does, instead of stopping.
type Dial struct {
	Least, Most int
	PerTurn     int
	Wrap        bool

	mu    sync.Mutex
	value int
	down  bool
	angle float64
	carry float64
	// touching is a touchscreen pan under way; the mouse path stands aside meanwhile,
	// so one drag is never counted twice.
	touching bool
}

func (d *Dial) Get() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.value
}

func (d *Dial) Set(v int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.value = d.fit(v)
	d.carry = 0
}

// Add steps the value by n, as a key beside the dial does.
func (d *Dial) Add(n int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.value = d.fit(d.value + n)
}

func (d *Dial) fit(v int) int {
	if !d.Wrap {
		return min(max(v, d.Least), d.Most)
	}
	span := d.Most - d.Least + 1
	return d.Least + ((v-d.Least)%span+span)%span
}

// Turned is how many steps a turn from one angle to the next makes, and what is left
// over; angles are in radians and a turn never jumps more than half way round.
func Turned(from, to float64, perTurn int, carry float64) (steps int, left float64) {
	delta := math.Remainder(to-from, 2*math.Pi)
	carry += delta / (2 * math.Pi) * float64(perTurn)
	steps = int(carry)
	return steps, carry - float64(steps)
}

func (d *Dial) release() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.down = false
}

func (d *Dial) touch(on bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.touching = on
}

func (d *Dial) isTouching() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.touching
}

// press starts a turn where the finger lands.
func (d *Dial) press(x, y float32) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.down = true
	d.angle = math.Atan2(float64(y), float64(x))
	d.carry = 0
}

func (d *Dial) move(x, y float32) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.down {
		return false
	}
	to := math.Atan2(float64(y), float64(x))
	var steps int
	steps, d.carry = Turned(d.angle, to, d.PerTurn, d.carry)
	d.angle = to
	if steps == 0 {
		return false
	}
	d.value = d.fit(d.value + steps)
	return true
}

// Look is what the dial draws.
type Look struct {
	ID      string
	Side    float32
	Palette theme.Theme
	// Label is the value as the middle of the dial reads it.
	Label string
	// Under is a smaller line below the label.
	Under string
}

// View draws the dial and turns it under the finger.
func (d *Dial) View(l Look) gogui.View {
	value := d.Get()
	share := 0.0
	if d.PerTurn > 0 {
		share = float64(((value%d.PerTurn)+d.PerTurn)%d.PerTurn) / float64(d.PerTurn)
	}
	side := l.Side
	wide := side * 0.08
	radius := side/2 - wide
	accent := widgets.Color(l.Palette.Accent)
	track := widgets.Color(l.Palette.Accent.Blend(l.Palette.Surface, 0.8))
	knob := widgets.Color(l.Palette.Text)
	big := clockview.Lettering(glyph.TypefaceBold, side*0.2, l.Palette.Text)
	small := clockview.Lettering(glyph.TypefaceRegular, side*0.08, l.Palette.Muted)

	canvas := gogui.DrawCanvas(gogui.DrawCanvasCfg{
		ID:      l.ID + "-canvas",
		Width:   side,
		Height:  side,
		Version: uint64(value)<<8 | uint64(side),
		OnDraw: func(dc *gogui.DrawContext) {
			cx, cy := side/2, side/2
			dc.Circle(cx, cy, radius, track, wide)
			start := float32(-math.Pi / 2)
			sweep := float32(2 * math.Pi * share)
			if sweep > 0 {
				dc.ArcStyled(cx, cy, radius, radius, start, sweep, accent, wide,
					gogui.StrokeStyle{Cap: gogui.StrokeRoundCap})
			}
			at := float64(start + sweep)
			kx := cx + radius*float32(math.Cos(at))
			ky := cy + radius*float32(math.Sin(at))
			dc.FilledCircle(kx, ky, wide*0.9, knob)

			tall := dc.FontHeight(big)
			block := tall
			if l.Under != "" {
				block += dc.FontHeight(small)
			}
			top := cy - block/2
			dc.Text(cx-dc.TextWidth(l.Label, big)/2, top, l.Label, big)
			if l.Under != "" {
				dc.Text(cx-dc.TextWidth(l.Under, small)/2, top+tall, l.Under, small)
			}
		},
	})

	at := func(e gogui.EventCtx) (float32, float32) {
		s := e.Layout.Shape
		return e.Event.MouseX - s.X - side/2, e.Event.MouseY - s.Y - side/2
	}
	touched := func(e gogui.EventCtx) (float32, float32) {
		s := e.Layout.Shape
		return e.Event.CentroidX - s.X - side/2, e.Event.CentroidY - s.Y - side/2
	}
	return gogui.Column(gogui.ContainerCfg{
		ID:      l.ID,
		Width:   side,
		Height:  side,
		Sizing:  gogui.FixedFixed,
		Padding: gogui.NoPadding,
		Content: []gogui.View{canvas},
		// A finger turns the dial as a pan, which the touchscreen reports as a gesture.
		OnGesture: func(e gogui.EventCtx) {
			if e.Event == nil || e.Event.GestureType != gogui.GesturePan {
				return
			}
			switch e.Event.GesturePhase {
			case gogui.GesturePhaseBegan:
				d.touch(true)
				d.press(touched(e))
			case gogui.GesturePhaseChanged:
				if d.move(touched(e)) {
					e.Window.InvalidateLayout()
				}
			default:
				d.touch(false)
				d.release()
			}
			e.Consume()
		},
		// A mouse turns it too, which is how it is tried on a desktop.
		OnMouseDown: func(e gogui.EventCtx) {
			if e.Event != nil && !d.isTouching() {
				d.press(at(e))
			}
			e.Consume()
		},
		OnMouseMove: func(e gogui.EventCtx) {
			if e.Event != nil && !d.isTouching() && d.move(at(e)) {
				e.Window.InvalidateLayout()
			}
		},
		OnMouseUp: func(e gogui.EventCtx) {
			if !d.isTouching() {
				d.release()
			}
			e.Consume()
		},
	})
}
