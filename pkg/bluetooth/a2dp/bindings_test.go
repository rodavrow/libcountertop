package a2dp

import (
	"slices"
	"time"

	"github.com/ygelfand/libcountertop/pkg/audio/background"
	"github.com/ygelfand/libcountertop/pkg/audio/mix"
	"github.com/ygelfand/libcountertop/pkg/media/nowplaying"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type fakeQueue struct {
	samples []int16
	latency time.Duration
}

func (q *fakeQueue) Play(s []int16) { q.samples = append(q.samples, s...) }
func (q *fakeQueue) Drain()         { q.samples = nil }
func (q *fakeQueue) Queued() int    { return len(q.samples) / 2 }

func (q *fakeQueue) Lead() time.Duration {
	return time.Duration(q.Queued())*time.Second/Rate + q.latency
}

type fakeMedia struct{}

func (fakeMedia) Began(nowplaying.Source)   {}
func (fakeMedia) Ended(nowplaying.Source)   {}
func (fakeMedia) Release(nowplaying.Source) {}
func (fakeMedia) Changed()                  {}

type fakeSettings struct{ held schema.Bluetooth }

func (f *fakeSettings) Read() schema.Bluetooth { return f.held }
func (f *fakeSettings) Update(change func(*schema.Bluetooth)) error {
	change(&f.held)
	return nil
}

type fakeVolume struct{}

func (fakeVolume) Level() int             { return 100 }
func (fakeVolume) Set(int)                {}
func (fakeVolume) Watch(func(int)) func() { return func() {} }

type level struct{ percent int }

func (l *level) Level() int             { return l.percent }
func (l *level) Set(percent int)        { l.percent = percent }
func (l *level) Watch(func(int)) func() { return func() {} }

type fakeEngine struct {
	outputs []mix.Output
	local   bool
	active  bool
}

func (e *fakeEngine) Active() bool { return e.active }

type fakePlayer struct {
	did []string
	now nowplaying.Now
}

func (p *fakePlayer) Now() nowplaying.Now { return p.now }

func (p *fakePlayer) Pause()    { p.did = append(p.did, "pause") }
func (p *fakePlayer) Unpause()  { p.did = append(p.did, "play") }
func (p *fakePlayer) Stop()     { p.did = append(p.did, "stop") }
func (p *fakePlayer) Next()     { p.did = append(p.did, "next") }
func (p *fakePlayer) Previous() { p.did = append(p.did, "previous") }

func (e *fakeEngine) Add(o mix.Output) {
	if !slices.Contains(e.outputs, o) {
		e.outputs = append(e.outputs, o)
	}
}

func (e *fakeEngine) Remove(o mix.Output) {
	e.outputs = slices.DeleteFunc(e.outputs, func(have mix.Output) bool { return have == o })
}

func (e *fakeEngine) SetLocal(on bool) { e.local = on }

func testSink() *Sink {
	return New(
		Dependencies{
			Queue:       &fakeQueue{},
			Engine:      &fakeEngine{},
			Player:      &fakePlayer{},
			Settings:    &fakeSettings{held: schema.Bluetooth{Speaker: true}},
			Media:       fakeMedia{},
			Volume:      fakeVolume{},
			Arbitration: &background.Arbiter{},
		},
	)
}
