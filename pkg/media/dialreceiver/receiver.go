// Package dialreceiver lists the device in YouTube's cast menus over DIAL and plays through a lounge of its own.
package dialreceiver

import (
	"context"
	"log/slog"
	"sync"
	"time"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/ygelfand/libcountertop/pkg/fetch"
	"github.com/ygelfand/libcountertop/pkg/media/cast"
	"github.com/ygelfand/libcountertop/pkg/media/cast/preferences"
	"github.com/ygelfand/libcountertop/pkg/media/cast/protocols/youtube"
	"github.com/ygelfand/libcountertop/pkg/media/castreceiver"
	"github.com/ygelfand/libcountertop/pkg/media/dial"
	"github.com/ygelfand/libcountertop/pkg/media/playback"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
	setting "github.com/ygelfand/libcountertop/pkg/settings"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
	"github.com/ygelfand/libcountertop/pkg/settings/storage"
)

type Options struct {
	Settings     storage.Section[schema.Dial]
	Cast         storage.Section[schema.Cast]
	DeviceID     uint32
	Network      func(ctx context.Context) bool
	Prefix       string
	Name         func() string
	Manufacturer string
	Model        string
	Volume       castreceiver.Volume
	Video        func() playback.Target
	Output       func(ended func()) playback.Output
	Resample     func(from int) func(stereo []int16) []int16
	TV           youtube.TV
}

type Receiver struct {
	o     Options
	knobs *Controls

	mu   sync.Mutex
	ctx  context.Context
	stop context.CancelFunc
}

func New(o Options) *Receiver {
	r := &Receiver{o: o}
	r.knobs = &Controls{
		Table:  NewTable(),
		Device: o.DeviceID,
		Read:   o.Settings.Read,
		Save:   r.save,
	}
	return r
}

func (r *Receiver) Name() string { return "dial receiver" }

func (r *Receiver) Entities() []esphome.Entity { return r.knobs.Entities() }

func (r *Receiver) Settings() *Controls { return r.knobs }

func (r *Receiver) Enabled() bool { return r.o.Settings.Read().Enabled }

func (r *Receiver) SetEnabled(on bool) {
	if err := r.knobs.Change("enabled", setting.OnOff(on)); err != nil {
		slog.Error("saving a setting failed", "setting", "dial enabled", "err", err)
	}
}

func (r *Receiver) save(s Setting, v string) error {
	was := r.Enabled()
	if err := setting.Store(r.o.Settings, s, v); err != nil {
		return err
	}
	if now := r.Enabled(); now != was {
		r.turn(now)
	}
	return nil
}

func (r *Receiver) Run(ctx context.Context) error {
	r.mu.Lock()
	r.ctx = ctx
	r.mu.Unlock()
	if r.Enabled() && r.o.Network(ctx) {
		r.turn(r.Enabled())
	}
	<-ctx.Done()
	r.turn(false)
	return nil
}

func (r *Receiver) turn(on bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stop != nil {
		r.stop()
		r.stop = nil
	}
	if !on || r.ctx == nil || r.ctx.Err() != nil {
		return
	}
	ctx, stop := context.WithCancel(r.ctx)
	r.stop = stop

	lounge := youtube.New(r.env(), r.o.TV)
	apps := map[string]dial.Launch{youtube.DialApp: lounge.Launch}
	if r.o.TV != nil {
		apps[youtube.DialTVApp] = lounge.Launch
	}
	server := dial.New(dial.Options{Device: r.device, Apps: apps})
	safe.Go("dial lounge", func() { lounge.Run(ctx) })
	safe.Go("dial", func() {
		if err := server.Run(ctx); err != nil {
			slog.Error("dial would not start", "err", err)
		}
	})
}

func (r *Receiver) name() string { return r.o.Name() + "-yt" }

func (r *Receiver) device() dial.Device {
	return dial.Device{
		Name:         r.name(),
		Manufacturer: r.o.Manufacturer,
		Model:        r.o.Model,
		UDN:          r.o.Settings.Read().Device,
	}
}

func (r *Receiver) env() cast.Env {
	v := r.o.Volume
	return cast.Env{
		Name:      r.name(),
		Model:     r.o.Model,
		HTTP:      fetch.Client(30 * time.Second),
		Long:      fetch.Client(0),
		Video:     r.o.Video,
		Volume:    v.Level,
		Muted:     v.Muted,
		SetVolume: v.SetLevel,
		SetMuted:  v.Mute,
		VolumeChanged: func(do func()) func() {
			return v.Listen(func(int) { do() })
		},
		Publish:     func(cast.Controls, *cast.Published) {},
		Output:      r.o.Output(func() {}),
		Resample:    r.o.Resample,
		Preferences: r.preferences(),
	}
}

func (r *Receiver) preferences() preferences.Provider {
	return preferences.Provider{
		Prefix: r.o.Prefix,
		Read: func() preferences.Settings {
			d := r.o.Settings.Read()
			return preferences.Settings{YouTube: preferences.YouTube{
				Device:      d.Device,
				Music:       d.Music,
				Video:       d.Video,
				TV:          d.TV,
				Skip:        r.o.Cast.Read().YouTube.Skip,
				OnDemand:    false,
				KeepPlaying: d.KeepPlaying,
			}}
		},
		Save: schema.NewDialWriter(r.o.Settings).Screens,
	}
}
