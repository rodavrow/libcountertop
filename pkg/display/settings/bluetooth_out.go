package settings

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/ygelfand/libcountertop/pkg/bluetooth/a2dp"
	"github.com/ygelfand/libcountertop/pkg/bluetooth/hci"
	"github.com/ygelfand/libcountertop/pkg/display/menu"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
	"github.com/ygelfand/libcountertop/pkg/say"
)

const bluetoothScanFor = 10 * time.Second

type BluetoothOut interface {
	Outputs() []a2dp.Output
	Inquire(ctx context.Context, within time.Duration) ([]hci.Found, error)
	Connect(address string) error
	Disconnect(address string) error
	Forget(address string) error
	SetAutoconnect(address string, on bool) error
	SetTrim(address string, db int) error
	SetInRoom(address string, on bool) error
	SetOffset(address string, ms int) error
	AlsoHere() bool
	SetAlsoHere(on bool) error
	MediaOnly() bool
	SetMediaOnly(on bool) error
	WatchOutputs(func())
}

type BluetoothOutPage struct {
	out   BluetoothOut
	stack *shell.Shell

	mu       sync.Mutex
	found    []hci.Found
	scanning bool
	scanned  bool
	failed   bool
}

func NewBluetoothOutPage(out BluetoothOut, stack *shell.Shell) *BluetoothOutPage {
	return &BluetoothOutPage{out: out, stack: stack}
}

func (p *BluetoothOutPage) Page() *shell.Page {
	return &shell.Page{
		Title:  say.T("features.output"),
		OnOpen: p.open,
		Build:  p.list,
		Actions: []shell.Action{
			{Label: say.T("bluetooth.out.scan"), Role: shell.Plain, Do: p.scan},
		},
	}
}

func (p *BluetoothOutPage) open() {
	p.out.WatchOutputs(p.stack.Redraw)
	p.scan()
}

// Minor audio/video classes 1, 2 and 6 are a headset, hands-free and headphones.
func outputGlyph(f hci.Found) string {
	switch f.Class[0] >> 2 {
	case 1, 2, 6:
		return "mdi:headphones"
	}
	return "mdi:speaker"
}

func outputState(o a2dp.Output) string {
	switch {
	case o.Playing:
		return say.T("bluetooth.out.playing")
	case o.Linked && (o.Stage == "streaming" || o.Stage == "suspended"):
		return say.T("bluetooth.out.connected")
	case o.Linked || o.Stage == "dialing":
		return say.T("bluetooth.out.connecting")
	}
	return say.T("bluetooth.out.off")
}

func outputLabel(o a2dp.Output) string {
	if o.Name != "" {
		return o.Name
	}
	return o.Address
}

func (p *BluetoothOutPage) list() ([]menu.Row, []func(int)) {
	p.mu.Lock()
	found, scanning, scanned, failed := p.found, p.scanning, p.scanned, p.failed
	p.mu.Unlock()

	also, mediaOnly := p.out.AlsoHere(), p.out.MediaOnly()
	rows := []menu.Row{
		{Label: say.T("bluetooth.out.also_here"), Kind: menu.Toggle, On: also},
		{Label: say.T("bluetooth.out.media_only"), Kind: menu.Toggle, On: mediaOnly},
	}
	acts := []func(int){
		func(int) {
			if err := p.out.SetAlsoHere(!also); err != nil {
				slog.Warn("bluetooth out also here", "err", err)
			}
			p.stack.Redraw()
		},
		func(int) {
			if err := p.out.SetMediaOnly(!mediaOnly); err != nil {
				slog.Warn("bluetooth out media only", "err", err)
			}
			p.stack.Redraw()
		},
	}

	known := map[string]bool{}
	for _, o := range p.out.Outputs() {
		known[o.Address] = true
		address := o.Address
		rows = append(rows, menu.Row{
			Glyph:  "mdi:bluetooth-audio",
			Label:  outputLabel(o),
			Value:  outputState(o),
			Kind:   menu.Chevron,
			Chosen: o.Playing,
			Open:   func() shell.View { return p.speaker(address) },
		})
		acts = append(acts, nil)
	}

	rows = append(rows, menu.Row{Label: say.T("bluetooth.out.nearby"), Dim: true})
	acts = append(acts, nil)

	var nearby []hci.Found
	for _, f := range found {
		if f.Audio() && !known[f.Address.String()] {
			nearby = append(nearby, f)
		}
	}

	note := func(text string) {
		rows = append(rows, menu.Row{Label: text, Dim: true})
		acts = append(acts, nil)
	}
	switch {
	case failed:
		note(say.T("bluetooth.out.failed"))
	case scanning && len(nearby) == 0:
		note(say.T("bluetooth.out.scanning"))
	case scanned && len(nearby) == 0:
		note(say.T("bluetooth.out.none"))
	}

	for _, f := range nearby {
		address := f.Address.String()
		label := f.Name
		if label == "" {
			label = address
		}
		rows = append(rows, menu.Row{Glyph: outputGlyph(f), Label: label})
		acts = append(acts, func(int) { p.act("connect", address, p.out.Connect) })
	}
	return rows, acts
}

func (p *BluetoothOutPage) find(address string) (a2dp.Output, bool) {
	for _, o := range p.out.Outputs() {
		if o.Address == address {
			return o, true
		}
	}
	return a2dp.Output{}, false
}

func (p *BluetoothOutPage) speaker(address string) *shell.Page {
	page := &shell.Page{}
	if o, ok := p.find(address); ok {
		page.Title = outputLabel(o)
	}
	page.Build = func() ([]menu.Row, []func(int)) {
		o, ok := p.find(address)
		if !ok {
			return nil, nil
		}

		link := menu.Row{Label: say.T("bluetooth.out.connect"), Value: outputState(o)}
		linkAct := func(int) { p.act("connect", address, p.out.Connect) }
		if o.Linked || o.Stage == "dialing" {
			link.Label = say.T("bluetooth.out.disconnect")
			linkAct = func(int) { p.act("disconnect", address, p.out.Disconnect) }
		}

		auto, room := o.Autoconnect, o.InRoom
		level, setLevel := steppedRow(
			say.T("bluetooth.out.level"),
			say.F("bluetooth.out.decibels", map[string]any{"N": o.Trim}),
			a2dp.TrimSteps,
			o.Trim,
			func(db int) error { return p.out.SetTrim(address, db) },
		)

		offset, setOffset := steppedRow(
			say.T("bluetooth.out.offset"),
			say.F("bluetooth.out.milliseconds", map[string]any{"N": o.Offset}),
			a2dp.OffsetSteps,
			o.Offset,
			func(ms int) error { return p.out.SetOffset(address, ms) },
		)

		delay := say.T("bluetooth.out.unreported")
		if o.Delay > 0 {
			delay = say.F("bluetooth.out.milliseconds", map[string]any{"N": o.Delay.Milliseconds()})
		}

		return []menu.Row{
			link,
			{Label: say.T("bluetooth.out.autoconnect"), Kind: menu.Toggle, On: auto},
			level,
			{Label: say.T("bluetooth.out.in_room"), Kind: menu.Toggle, On: room},
			{Label: say.T("bluetooth.out.delay"), Value: delay, Dim: true},
			offset,
			{Label: say.T("bluetooth.out.forget")},
		}, []func(int){
			linkAct,
			func(int) {
				if err := p.out.SetAutoconnect(address, !auto); err != nil {
					slog.Warn("bluetooth out autoconnect", "address", address, "err", err)
				}
				p.stack.Redraw()
			},
			setLevel,
			func(int) {
				if err := p.out.SetInRoom(address, !room); err != nil {
					slog.Warn("bluetooth out in room", "address", address, "err", err)
				}
				p.stack.Redraw()
			},
			nil,
			setOffset,
			func(int) {
				p.act("forget", address, p.out.Forget)
				p.stack.Remove(page)
			},
		}
	}
	return page
}

func (p *BluetoothOutPage) scan() {
	p.mu.Lock()
	if p.scanning {
		p.mu.Unlock()
		return
	}
	p.scanning, p.scanned, p.failed = true, false, false
	p.found = nil
	p.mu.Unlock()
	p.stack.Redraw()

	safe.Go("bluetooth out scan", func() {
		found, err := p.out.Inquire(context.Background(), bluetoothScanFor)
		p.mu.Lock()
		p.scanning, p.scanned = false, true
		p.found = found
		p.failed = err != nil && len(found) == 0
		p.mu.Unlock()
		if err != nil {
			slog.Warn("bluetooth out scan", "err", err)
		}
		p.stack.Redraw()
	})
}

func (p *BluetoothOutPage) act(what, address string, do func(string) error) {
	if err := do(address); err != nil {
		slog.Warn("bluetooth out "+what, "address", address, "err", err)
	}
	p.stack.Redraw()
}
