package settings

import (
	"sync"

	"github.com/ygelfand/libcountertop/pkg/display/clockview"
	"github.com/ygelfand/libcountertop/pkg/display/menu"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/display/visual"
	"github.com/ygelfand/libcountertop/pkg/say"
	config "github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type ClockPreview struct{ Look menu.Preview }

func (*ClockPreview) Covers() bool { return true }

type clockTrial struct {
	mu sync.Mutex
	at config.Placement
}

func (t *clockTrial) read() config.Placement {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.at
}

func (t *clockTrial) SetPosition(v config.Position) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.at.Position = v
}

func (t *clockTrial) SetAlign(v config.Align) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.at.Align = v
}

func (t *clockTrial) SetSize(v config.Size) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.at.Size = v
}

func (p *BasicPages) Visuals() *shell.Page {
	return VisualPicker(say.T("debug.visuals"), "", nil, nil, func(k visual.Kind) {
		p.options.Visuals.SetKind(k)
		p.options.Shell.Push(p.options.Visuals.View())
	}, p.options.Thumbnail, p.options.Previews)
}

func (p *BasicPages) Clocks() *shell.Page {
	kit := p.options.Previews
	return &shell.Page{
		Title: say.T("debug.clocks"),
		Build: func() ([]menu.Row, []func(int)) {
			rows, taps := Placing{
				Positions: config.Positions(),
				Aligns:    config.Aligns(),
				Read:      p.trial.read,
				Set:       p.trial,
			}.Rows(p.options.Shell)
			at := p.trial.read()
			for _, face := range clockview.Names() {
				rows = append(
					rows,
					menu.Row{Label: face.Label(), Preview: kit.ClockPlaced(face, at)},
				)
				taps = append(taps, func(int) {
					p.options.Shell.Push(&ClockPreview{Look: kit.ClockScreen(face, p.trial.read())})
				})
			}
			return rows, taps
		},
	}
}
