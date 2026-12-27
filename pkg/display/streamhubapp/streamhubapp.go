package streamhubapp

import (
	"log/slog"
	"strings"
	"sync"
	"time"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/apps"
	"github.com/ygelfand/libcountertop/pkg/display/covers"
	"github.com/ygelfand/libcountertop/pkg/display/navigation"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/media/streamhub"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
	"github.com/ygelfand/libcountertop/pkg/say"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

const (
	pictures    = 300
	channelsTab = "channels"
	pageSide    = 0.5
)

type Options struct {
	UI        *widgets.UI
	Shell     *shell.Shell
	StreamHub *streamhub.Service
	Clock24   func() bool
	Redraw    func()
}

type Browse struct{}

func (*Browse) Covers() bool { return true }

func (*Browse) Timeout() time.Duration { return shell.AppTimeout }

type App struct {
	o        Options
	browse   *Browse
	pictures *covers.Covers

	mu      sync.Mutex
	tab     string
	picking bool
	filter  string
	shift   time.Duration
	shown   *programme
	panel   panel
	zapped  time.Time
	fade    *time.Timer
}

func New(o Options) *App {
	a := &App{o: o, browse: &Browse{}, tab: channelsTab}
	a.pictures = covers.New(covers.Options{
		Prefix: "streamhub",
		Shape:  covers.Wide,
		Get:    o.StreamHub.Fetch,
		Redraw: a.redraw,
		Keep:   pictures,
	})
	return a
}

func (a *App) App() apps.App {
	return apps.App{
		ID:   schema.AppStreamHub,
		Name: func() string { return say.T("streamhub.app") },
		Icon: "mdi:satellite-uplink",
		Open: a.open,
	}
}

func (a *App) open() {
	a.o.StreamHub.Open()
	a.o.Shell.Push(a.browse)
}

func (a *App) Screen(v shell.View) *navigation.Screen {
	if v != a.browse {
		return nil
	}
	return &navigation.Screen{View: v, Build: a.build}
}

func cornerBand() float32 { return float32(widgets.CornerSide()) + 2*gogui.PadLarge }

func (a *App) build(w *gogui.Window) gogui.View {
	vw, vh := w.WindowSize()
	reach := style.Reach()
	content := []gogui.View{a.body(w)}
	if a.o.StreamHub.Status() == streamhub.Ready {
		content = []gogui.View{a.head(), a.body(w)}
	}
	return gogui.Column(gogui.ContainerCfg{
		Width:   float32(vw),
		Height:  float32(vh),
		Sizing:  gogui.FixedFixed,
		Padding: gogui.NoPadding,
		Spacing: gogui.NoSpacing,
		Color:   gogui.CurrentTheme().Cfg.ColorBackground,
		Content: []gogui.View{
			gogui.Column(gogui.ContainerCfg{
				Sizing:  gogui.FillFill,
				Padding: gogui.NewPadding(reach*0.4, reach*pageSide, reach*0.4, reach*pageSide),
				Spacing: gogui.SpacingMedium,
				Content: content,
			}),
			widgets.LeaveCorner(a.o.UI.Presses.Pressable, "streamhub-close", widgets.CornerSolid, 1,
				func() { a.o.Shell.Remove(a.browse) }),
		},
	})
}

func (a *App) head() gogui.View {
	a.mu.Lock()
	tab, picking := a.tab, a.picking
	a.mu.Unlock()
	name := say.T("streamhub.bouquets")
	if b, ok := a.o.StreamHub.Bouquet(); ok {
		name = b.Name
	}
	keys := []gogui.View{
		a.chip("streamhub-bouquet", "mdi:satellite-variant", name, picking, func() {
			a.mu.Lock()
			a.picking, a.filter, a.shown = !a.picking, "", nil
			a.mu.Unlock()
		}),
	}
	for _, t := range tabs {
		keys = append(keys, a.chip("streamhub-tab-"+t, "", say.T("streamhub."+t),
			!picking && tab == t, func() {
				a.mu.Lock()
				a.tab, a.picking, a.shown = t, false, nil
				a.mu.Unlock()
			}))
	}
	keys = append(keys,
		gogui.Row(gogui.ContainerCfg{Sizing: gogui.FillFit, Padding: gogui.NoPadding}),
		a.chip("streamhub-settings", "mdi:cog-outline", "", false, func() {
			a.o.Shell.OpenSettings(a.Page())
		}))
	return gogui.Row(gogui.ContainerCfg{
		Sizing:  gogui.FillFit,
		Padding: gogui.NewPadding(0, 0, 0, cornerBand()),
		Spacing: gogui.SpacingMedium,
		VAlign:  gogui.VAlignMiddle,
		Content: keys,
	})
}

func (a *App) body(w *gogui.Window) gogui.View {
	s := a.o.StreamHub
	if st := s.Status(); st != streamhub.Ready {
		return note(say.T("streamhub.status." + statusKey(st)))
	}
	a.mu.Lock()
	tab, picking := a.tab, a.picking
	a.mu.Unlock()
	if picking {
		return a.bouquets(w)
	}
	return a.tabBody(w, tab)
}

func statusKey(st streamhub.Status) string {
	return [...]string{
		"noserver", "signedout", "connecting", "ready", "refused", "unreachable",
	}[st]
}

func filtered(all []streamhub.Bouquet, want string) []streamhub.Bouquet {
	want = strings.ToLower(strings.TrimSpace(want))
	if want == "" {
		return all
	}
	var out []streamhub.Bouquet
	for _, b := range all {
		if strings.Contains(strings.ToLower(b.Name), want) {
			out = append(out, b)
		}
	}
	return out
}

func (a *App) watch(bouquet string, c streamhub.Channel) {
	a.closePanel(audioPanel)
	safe.Go("streamhub watch", func() {
		if err := a.o.StreamHub.Watch(bouquet, c); err != nil {
			slog.Warn("streamhub watch", "channel", c.Name, "err", err)
		}
		a.redraw()
	})
	a.linger()
}

func (a *App) redraw() {
	if a.o.Redraw != nil {
		a.o.Redraw()
	}
}
