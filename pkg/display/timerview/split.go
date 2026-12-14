package timerview

import (
	"fmt"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/assistant/timer"
	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/display/theme"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/say"
)

const (
	opPause  = "pause"
	opCancel = "cancel"
	splitMax = 4
)

type Cell struct{ X, Y, W, H float32 }

func splitCells(n int, w, h float32) []Cell {
	switch {
	case n <= 0:
		return nil
	case n == 1:
		return []Cell{{0, 0, w, h}}
	case n == 2:
		return []Cell{{0, 0, w / 2, h}, {w / 2, 0, w / 2, h}}
	}
	grid := []Cell{
		{0, 0, w / 2, h / 2},
		{w / 2, 0, w / 2, h / 2},
		{0, h / 2, w / 2, h / 2},
		{w / 2, h / 2, w / 2, h / 2},
	}
	return grid[:min(n, splitMax)]
}

func plusMark(n int) string {
	if n <= splitMax {
		return ""
	}
	return fmt.Sprintf("+%d", n-splitMax)
}

func shownEntries(c timer.Card) []timer.Entry {
	if len(c.All) > 0 {
		return c.All
	}
	if c.Ringing {
		return []timer.Entry{{Name: c.Name, Done: true}}
	}
	return nil
}

func (v *View) press(e timer.Entry, op string) func() {
	return func() {
		switch {
		case e.Done:
			v.Timers.Stop()
		case op == opCancel:
			v.Timers.Cancel(e.ID)
		case e.Paused:
			v.Timers.Resume(e.ID)
		default:
			v.Timers.Pause(e.ID)
		}
	}
}

func (v *View) cellTap(e timer.Entry) func() {
	if !e.Done {
		return nil
	}
	return func() { v.Timers.Stop() }
}

func cellLines(e timer.Entry) []string {
	if e.Done {
		return []string{e.Name, timer.Remaining(0) + " · " + say.T("timer.up")}
	}
	return nil
}

func dialNote(e timer.Entry) string {
	switch {
	case e.Done:
		return ""
	case e.Failed:
		return say.T("timer.failed")
	case e.Paused:
		return say.T("timer.paused")
	}
	return ""
}

func cellID(i int) string { return fmt.Sprintf("timer-split-%d-cell", i) }
func dialID(i int) string { return fmt.Sprintf("timer-split-%d", i) }

func (v *View) split(w *gogui.Window, c timer.Card) gogui.View {
	vw, vh := w.WindowSize()
	fw, fh := float32(vw), float32(vh)
	var head gogui.View
	if !c.Ringing {
		side := style.Reach()
		margin := side * 0.3
		head = gogui.Row(gogui.ContainerCfg{
			Width:   fw,
			Height:  side + 2*margin,
			Sizing:  gogui.FixedFixed,
			HAlign:  gogui.HAlignRight,
			VAlign:  gogui.VAlignMiddle,
			Padding: gogui.NewPadding(margin, margin, margin, margin),
			Content: []gogui.View{v.minimizeKey(side)},
		})
		fh -= side + 2*margin
	}
	entries := shownEntries(c)
	cells := splitCells(len(entries), fw, fh)
	views := make([]gogui.View, len(cells))
	for i, cell := range cells {
		mark := ""
		if i == len(cells)-1 {
			mark = plusMark(len(entries))
		}
		views[i] = v.splitCell(w, i, entries[i], cell, mark)
	}

	var rows []gogui.View
	switch len(views) {
	case 1:
		rows = views
	case 2:
		rows = []gogui.View{splitRow(views)}
	default:
		rows = []gogui.View{splitRow(views[:2]), splitRow(views[2:])}
	}
	if head != nil {
		rows = append([]gogui.View{head}, rows...)
	}
	return gogui.Column(
		widgets.Blocking(
			splitScreenCfg(rows, fw, float32(vh), widgets.Color(v.UI.Palette().Background)),
		),
	)
}

func splitScreenCfg(rows []gogui.View, w, h float32, back gogui.Color) gogui.ContainerCfg {
	return gogui.ContainerCfg{
		ID:      "timer-split",
		Width:   w,
		Height:  h,
		Sizing:  gogui.FixedFixed,
		Color:   back,
		Radius:  gogui.NoRadius,
		Padding: gogui.NoPadding,
		Spacing: gogui.NoSpacing,
		Content: rows,
	}
}

func splitRowCfg(views []gogui.View) gogui.ContainerCfg {
	return gogui.ContainerCfg{
		Sizing:  gogui.FillFit,
		Padding: gogui.NoPadding,
		Spacing: gogui.NoSpacing,
		Content: views,
	}
}

func splitRow(views []gogui.View) gogui.View { return gogui.Row(splitRowCfg(views)) }

func (v *View) splitCell(w *gogui.Window, i int, e timer.Entry, cell Cell, mark string) gogui.View {
	t := gogui.CurrentTheme()
	pal := v.UI.Palette()
	id := dialID(i)
	card := timer.Card{Showing: true, Ringing: e.Done, Name: e.Name, Left: e.Left, Of: e.Of}

	side, key := cellSizes(cell)
	left, right := cellKeys(e)
	dialRow := []gogui.View{
		v.roundKey(id+"-"+left, keyGlyph(e, left), key, v.press(e, left)),
		v.dialAs(w, card, side, id, dialNote(e)),
	}
	if right != "" {
		dialRow = append(
			dialRow,
			v.roundKey(id+"-"+right, keyGlyph(e, right), key, v.press(e, right)),
		)
	} else {
		dialRow = append(
			dialRow,
			gogui.Row(gogui.ContainerCfg{Width: key, Height: key, Sizing: gogui.FixedFixed}),
		)
	}
	content := []gogui.View{gogui.Row(gogui.ContainerCfg{
		Sizing:  gogui.FitFit,
		VAlign:  gogui.VAlignMiddle,
		Padding: gogui.NoPadding,
		Spacing: gogui.SpacingLarge,
		Content: dialRow,
	})}

	for _, line := range cellLines(e) {
		st := t.TextStyleTitle
		st.Color, st.Align = widgets.Color(pal.Muted), gogui.TextAlignCenter
		content = append(content, gogui.Label(line, st))
	}
	if mark != "" {
		st := t.TextStyleTitle
		st.Color = widgets.Color(pal.Muted)
		content = append(content, gogui.Label(mark, st))
	}

	cfg := gogui.ContainerCfg{
		ID:      cellID(i),
		Width:   cell.W,
		Height:  cell.H,
		Sizing:  gogui.FixedFixed,
		HAlign:  gogui.HAlignCenter,
		VAlign:  gogui.VAlignMiddle,
		Padding: gogui.PaddingLarge,
		Spacing: gogui.SpacingMedium,
		Clip:    true,
		Content: content,
	}
	if tap := v.cellTap(e); tap != nil {
		return v.UI.Presses.Pressable(gogui.Column, cfg, func(gogui.EventCtx) { tap() })
	}
	return gogui.Column(cfg)
}

func cellSizes(cell Cell) (dial, key float32) {
	short := min(cell.W, cell.H)
	key = max(short*0.13, 72)
	dial = min(cell.H*0.58, cell.W*0.46)
	return dial, key
}

func cellKeys(e timer.Entry) (left, right string) {
	if e.Done {
		return opCancel, ""
	}
	return opCancel, opPause
}

func keyGlyph(e timer.Entry, op string) string {
	switch {
	case op == opCancel:
		return gogui.IconClose
	case e.Paused:
		return gogui.IconPlay
	}
	return gogui.IconPause
}

func roundKeyFill(pal theme.Theme) gogui.Color { return widgets.Color(pal.Surface) }

func (v *View) roundKey(id, glyph string, side float32, do func()) gogui.View {
	pal := v.UI.Palette()
	st := widgets.IconStyle(widgets.Color(pal.Text))
	st.Size = side * 0.5
	return v.UI.Presses.Inked(gogui.Column, gogui.ContainerCfg{
		ID:      id,
		Width:   side,
		Height:  side,
		Sizing:  gogui.FixedFixed,
		Padding: gogui.NoPadding,
		HAlign:  gogui.HAlignCenter,
		VAlign:  gogui.VAlignMiddle,
		Radius:  gogui.RadiusPx(side / 2),
		Color:   roundKeyFill(pal),
		Content: []gogui.View{gogui.Label(glyph, st)},
	}, widgets.Color(pal.Text), func(gogui.EventCtx) { do() })
}

// Keys a running timer offers beside its dial.
const (
	KeyCancel = opCancel
	KeyPause  = opPause
)

// Dial is a timer's countdown ring, drawn as the overlay draws it.
func (v *View) Dial(w *gogui.Window, e timer.Entry, side float32, id string) gogui.View {
	card := timer.Card{Showing: true, Ringing: e.Done, Name: e.Name, Left: e.Left, Of: e.Of}
	return v.dialAs(w, card, side, id, dialNote(e))
}

// Key is a timer's round key: cancel, or pause that turns into resume.
func (v *View) Key(e timer.Entry, op, id string, side float32) gogui.View {
	return v.roundKey(id, keyGlyph(e, op), side, v.press(e, op))
}
