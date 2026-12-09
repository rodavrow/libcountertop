package a2dp

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/ygelfand/libcountertop/pkg/bluetooth/hci"
	"github.com/ygelfand/libcountertop/pkg/bluetooth/pair"
	setting "github.com/ygelfand/libcountertop/pkg/settings"
)

type Output struct {
	Address     string
	Name        string
	Stage       string
	Linked      bool
	Playing     bool
	Autoconnect bool
	Trim        int
	InRoom      bool
	Offset      int
	Delay       time.Duration
	Handle      uint16
	Absolute    bool
}

type Incoming struct {
	Handle   uint16
	Address  string
	Name     string
	Selected bool
	Playing  bool
}

func (s *Sink) Incoming() []Incoming {
	links := s.connections()
	if links == nil {
		return nil
	}
	links.mu.Lock()
	defer links.mu.Unlock()
	active := links.active.Load()
	out := make([]Incoming, 0, len(links.peers))
	for h, p := range links.peers {
		out = append(out, Incoming{Handle: h, Address: p.address.String(), Name: p.sink.Label(),
			Selected: p.sink == active, Playing: p.sink.playing()})
	}
	slices.SortFunc(out, func(a, b Incoming) int { return cmp.Compare(a.Handle, b.Handle) })
	return out
}

func (s *Sink) Radio() (hci.RadioState, error) {
	radio := s.options.Radio()
	if radio == nil || !radio.Up() {
		return hci.RadioState{}, fmt.Errorf("bluetooth: the radio is not up")
	}
	return radio.State()
}

const (
	redialEvery   = 10 * time.Second
	redialFirst   = 30 * time.Second
	redialLongest = 5 * time.Minute
	pageLongest   = 30 * time.Second
)

var TrimSteps = []int{-18, -15, -12, -9, -6, -3, 0}

const (
	offsetStep    = 10
	offsetLongest = 200
)

var OffsetSteps = func() []int {
	var steps []int
	for ms := -offsetLongest; ms <= offsetLongest; ms += offsetStep {
		steps = append(steps, ms)
	}
	return steps
}()

func (s *Sink) offset(address string) time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sp := s.speakers.find(address); sp != nil {
		return time.Duration(sp.Offset) * time.Millisecond
	}
	return 0
}

type redial struct {
	at   time.Time
	wait time.Duration
}

func (s *Sink) remembers(address string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.speakers.find(address) != nil
}

func (s *Sink) trim(address string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sp := s.speakers.find(address); sp != nil {
		return sp.Trim
	}
	return 0
}

func (s *Sink) inRoom(address string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	sp := s.speakers.find(address)
	return sp != nil && sp.InRoom
}

func (s *Sink) wanted() []pair.Addr {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []pair.Addr
	for _, sp := range s.speakers.List {
		if !sp.Autoconnect || s.parked[sp.Address] {
			continue
		}
		if a, err := pair.Parse(sp.Address); err == nil {
			out = append(out, a)
		}
	}
	return out
}

func (s *Sink) change(address string, edit func(*speakers, *Speaker)) error {
	s.mu.Lock()
	sp := s.speakers.find(address)
	if sp == nil {
		s.mu.Unlock()
		return fmt.Errorf("bluetooth: %s is not a remembered speaker", address)
	}
	edit(&s.speakers, sp)
	err := s.speakers.save()
	s.mu.Unlock()
	s.notify()
	return err
}

func (s *Sink) notify() {
	if watch := s.watch.Load(); watch != nil {
		(*watch)()
	}
}

func (s *Sink) restart() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Sink) Connect(address string) error {
	a, err := pair.Parse(address)
	if err != nil {
		return err
	}
	address = a.String()

	s.mu.Lock()
	if sp := s.speakers.remember(address); sp.Name == "" {
		sp.Name = s.scanned[address]
	}
	delete(s.parked, address)
	s.tapped[address] = time.Now()
	err = s.speakers.save()
	s.mu.Unlock()
	if err != nil {
		slog.Warn("bluetooth out remembering", "address", address, "err", err)
	}
	s.notify()

	if links := s.connections(); links != nil {
		return links.dial(a)
	}
	s.restart()
	return nil
}

func (s *Sink) Disconnect(address string) error {
	a, err := pair.Parse(address)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.parked[a.String()] = true
	delete(s.tapped, a.String())
	s.mu.Unlock()
	s.notify()
	return s.drop(a)
}

func (s *Sink) Forget(address string) error {
	a, err := pair.Parse(address)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.speakers.forget(a.String())
	delete(s.parked, a.String())
	delete(s.tapped, a.String())
	err = s.speakers.save()
	s.mu.Unlock()
	if err != nil {
		slog.Warn("bluetooth out forgetting", "address", a, "err", err)
	}
	s.notify()

	links := s.connections()
	if links == nil {
		keys, err := pair.Open(s.options.Bonds)
		if err != nil {
			return err
		}
		return keys.Forget(a)
	}
	if pairs := links.pairs(); pairs != nil {
		links.mu.Lock()
		err := pairs.Forget(a)
		links.mu.Unlock()
		if err != nil {
			slog.Warn("bluetooth out forgetting the key", "address", a, "err", err)
		}
	}
	return s.drop(a)
}

func (s *Sink) drop(a pair.Addr) error {
	links := s.connections()
	if links == nil {
		return nil
	}
	links.mu.Lock()
	var cmd *pair.Command
	for _, o := range links.outputs {
		if o.address == a {
			c := pair.Disconnect(o.handle)
			cmd = &c
		}
	}
	links.mu.Unlock()
	if cmd == nil {
		return nil
	}
	return s.options.Radio().Issue(*cmd)
}

func (s *Sink) SetAutoconnect(address string, on bool) error {
	err := s.change(address, func(_ *speakers, sp *Speaker) { sp.Autoconnect = on })
	if err == nil && on && s.connections() == nil {
		s.restart()
	}
	return err
}

func (s *Sink) SetTrim(address string, db int) error {
	return s.change(address, func(_ *speakers, sp *Speaker) { sp.Trim = min(db, 0) })
}

func (s *Sink) SetOffset(address string, ms int) error {
	ms = max(-offsetLongest, min(ms, offsetLongest))
	return s.change(address, func(_ *speakers, sp *Speaker) { sp.Offset = ms })
}

func (s *Sink) SetInRoom(address string, on bool) error {
	return s.change(address, func(_ *speakers, sp *Speaker) { sp.InRoom = on })
}

func (s *Sink) AlsoHere() bool { return s.options.Settings.Read().AlsoHere }

func (s *Sink) SetAlsoHere(on bool) error { return s.knobs.Change("also_here", setting.OnOff(on)) }

func (s *Sink) MediaOnly() bool { return s.options.Settings.Read().MediaOnly }

func (s *Sink) SetMediaOnly(on bool) error {
	return s.knobs.Change("media_only", setting.OnOff(on))
}

func (s *Sink) WatchOutputs(f func()) {
	if f == nil {
		s.watch.Store(nil)
		return
	}
	s.watch.Store(&f)
}

func (s *Sink) Outputs() []Output {
	s.mu.Lock()
	list := slices.Clone(s.speakers.List)
	tapped := maps.Clone(s.tapped)
	s.mu.Unlock()

	linked := map[string]Output{}
	var dialing string
	if links := s.connections(); links != nil {
		links.mu.Lock()
		for _, o := range links.outputs {
			linked[o.address.String()] = Output{Name: o.name, Stage: o.stage(), Linked: true,
				Playing: o.playing(), Delay: o.reported(), Handle: o.handle,
				Absolute: o.source != nil && o.source.Absolute()}
		}
		if !links.dialing.at.IsZero() {
			dialing = links.dialing.address.String()
		}
		links.mu.Unlock()
	}

	out := make([]Output, 0, len(list))
	for _, sp := range list {
		o := linked[sp.Address]
		o.Address, o.Autoconnect, o.Trim = sp.Address, sp.Autoconnect, sp.Trim
		o.InRoom, o.Offset = sp.InRoom, sp.Offset
		if o.Name == "" {
			o.Name = sp.Name
		}
		switch {
		case o.Linked:
		case sp.Address == dialing, time.Since(tapped[sp.Address]) < pageLongest:
			o.Stage = "dialing"
		default:
			o.Stage = "off"
		}
		out = append(out, o)
	}
	slices.SortFunc(out, func(a, b Output) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Address, b.Address))
	})
	return out
}

func (s *Sink) rename(address, name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sp := s.speakers.find(address); sp != nil && sp.Name != name {
		sp.Name = name
		if err := s.speakers.save(); err != nil {
			slog.Warn("bluetooth out naming", "address", address, "err", err)
		}
	}
}

func (s *Sink) Inquire(ctx context.Context, within time.Duration) ([]hci.Found, error) {
	radio := s.options.Radio()
	if !radio.Up() {
		return nil, fmt.Errorf("bluetooth: the radio is not up")
	}

	seen := map[pair.Addr]hci.Found{}
	err := radio.Inquire(ctx, within, func(f hci.Found) {
		if was, ok := seen[f.Address]; ok && f.Name == "" {
			f.Name = was.Name
		}
		seen[f.Address] = f
	})
	s.mu.Lock()
	for _, f := range seen {
		if f.Name != "" {
			s.scanned[f.Address.String()] = f.Name
		}
	}
	s.mu.Unlock()

	out := make([]hci.Found, 0, len(seen))
	for _, f := range seen {
		out = append(out, f)
	}
	slices.SortFunc(out, func(a, b hci.Found) int { return cmp.Compare(b.RSSI, a.RSSI) })
	return out, err
}

type dialing struct {
	address pair.Addr
	at      time.Time
}

func (c *connections) dial(a pair.Addr) error {
	c.mu.Lock()
	for _, o := range c.outputs {
		if o.address == a {
			c.mu.Unlock()
			return nil
		}
	}
	if !c.dialing.at.IsZero() {
		c.mu.Unlock()
		return nil
	}
	pairs := c.pairs()
	if pairs == nil {
		c.mu.Unlock()
		return fmt.Errorf("bluetooth: pairing is not running")
	}
	cmd := pairs.Dial(a)
	c.dialing = dialing{address: a, at: time.Now()}
	c.mu.Unlock()
	c.host.notify()

	slog.Info("bluetooth out dialing", "address", a)
	if err := c.host.options.Radio().Issue(cmd); err != nil {
		c.mu.Lock()
		c.dialing = dialing{}
		c.mu.Unlock()
		c.host.notify()
		return err
	}
	return nil
}

func (c *connections) busy() bool {
	active := c.active.Load()
	return active != nil && active.playing()
}

func (c *connections) redialing(ctx context.Context) {
	tick := time.NewTicker(redialEvery)
	defer tick.Stop()
	retry := map[pair.Addr]*redial{}

	for {
		now := time.Now()
		c.mu.Lock()
		if !c.dialing.at.IsZero() && now.Sub(c.dialing.at) > pageLongest {
			c.dialing = dialing{}
		}
		linked := map[pair.Addr]bool{}
		for _, o := range c.outputs {
			linked[o.address] = true
		}
		quiet := c.dialing.at.IsZero() && !c.busy()
		c.mu.Unlock()

		if quiet {
			for _, a := range c.host.wanted() {
				if linked[a] {
					delete(retry, a)
					continue
				}
				r := retry[a]
				if r == nil {
					r = &redial{}
					retry[a] = r
				}
				if now.Before(r.at) {
					continue
				}
				r.wait = min(max(r.wait*2, redialFirst), redialLongest)
				r.at = now.Add(r.wait)
				if err := c.dial(a); err != nil {
					slog.Warn("bluetooth out dialing", "address", a, "err", err)
				}
				break
			}
		}

		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
