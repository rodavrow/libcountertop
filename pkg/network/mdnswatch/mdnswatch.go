package mdnswatch

import (
	"context"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/libp2p/zeroconf/v2"

	"github.com/ygelfand/libcountertop/pkg/hook"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
)

const (
	domain = "local."
	listen = 4 * time.Second
	every  = 30 * time.Second
	missed = 6
)

// Entry is one service instance as last seen on the network.
type Entry struct {
	Instance string
	Host     string
	Port     int
	Addrs    []netip.Addr
	Text     []string
	Seen     time.Time
}

// Watcher keeps the instances of one mDNS service type, refreshed by periodic browses.
type Watcher struct {
	service string

	Found   hook.Hook[Entry]
	Changed hook.Hook[Entry]
	Lost    hook.Hook[Entry]

	sweeping sync.Mutex
	mu       sync.Mutex
	entries  map[string]Entry
	swept    time.Time
}

func New(service string) *Watcher {
	return &Watcher{service: service, entries: map[string]Entry{}}
}

func (w *Watcher) Run(ctx context.Context) error {
	for {
		w.Sweep(ctx)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(every):
		}
	}
}

// Sweep browses for the service now and returns when the browse ends.
func (w *Watcher) Sweep(ctx context.Context) {
	w.sweeping.Lock()
	defer w.sweeping.Unlock()
	start := time.Now()
	bctx, cancel := context.WithTimeout(ctx, listen)
	defer cancel()
	found := make(chan *zeroconf.ServiceEntry, 8)
	done := make(chan struct{})
	safe.Go("mdns browse "+w.service, func() {
		defer close(done)
		if err := zeroconf.Browse(bctx, w.service, domain, found); err != nil {
			slog.Debug("mdns browse", "service", w.service, "err", err)
		}
	})
	for {
		select {
		case <-bctx.Done():
			<-done
			w.finish(start)
			return
		case <-done:
			w.finish(start)
			return
		case e, ok := <-found:
			if !ok {
				<-done
				w.finish(start)
				return
			}
			w.saw(entryOf(e, time.Now()))
		}
	}
}

func (w *Watcher) Entries() []Entry {
	return w.since(time.Time{})
}

// Recent returns the instances seen since the last completed sweep began.
func (w *Watcher) Recent() []Entry {
	w.mu.Lock()
	swept := w.swept
	w.mu.Unlock()
	return w.since(swept)
}

func (w *Watcher) Find(instance string) (Entry, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	e, ok := w.entries[instance]
	return clone(e), ok
}

// Touch marks an instance as seen now.
func (w *Watcher) Touch(instance string) {
	w.mu.Lock()
	if e, ok := w.entries[instance]; ok {
		e.Seen = time.Now()
		w.entries[instance] = e
	}
	w.mu.Unlock()
}

func (w *Watcher) since(t time.Time) []Entry {
	w.mu.Lock()
	out := make([]Entry, 0, len(w.entries))
	for _, e := range w.entries {
		if !e.Seen.Before(t) {
			out = append(out, clone(e))
		}
	}
	w.mu.Unlock()
	slices.SortFunc(out, func(a, b Entry) int { return strings.Compare(a.Instance, b.Instance) })
	return out
}

func (w *Watcher) saw(e Entry) {
	w.mu.Lock()
	old, known := w.entries[e.Instance]
	w.entries[e.Instance] = e
	w.mu.Unlock()
	switch {
	case !known:
		w.Found.Emit(clone(e))
	case !same(old, e):
		w.Changed.Emit(clone(e))
	}
}

func (w *Watcher) finish(start time.Time) {
	gone := start.Add(-missed * every)
	w.mu.Lock()
	w.swept = start
	var lost []Entry
	for k, e := range w.entries {
		if e.Seen.Before(gone) {
			lost = append(lost, e)
			delete(w.entries, k)
		}
	}
	w.mu.Unlock()
	for _, e := range lost {
		w.Lost.Emit(e)
	}
}

func entryOf(e *zeroconf.ServiceEntry, now time.Time) Entry {
	out := Entry{
		Instance: e.Instance,
		Host:     strings.TrimSuffix(e.HostName, "."),
		Port:     e.Port,
		Text:     slices.Clone(e.Text),
		Seen:     now,
	}
	for _, ips := range [][]net.IP{e.AddrIPv4, e.AddrIPv6} {
		for _, ip := range ips {
			if a, ok := netip.AddrFromSlice(ip); ok {
				out.Addrs = append(out.Addrs, a.Unmap())
			}
		}
	}
	return out
}

func same(a, b Entry) bool {
	return a.Host == b.Host && a.Port == b.Port && slices.Equal(a.Addrs, b.Addrs) &&
		slices.Equal(a.Text, b.Text)
}

func clone(e Entry) Entry {
	e.Addrs = slices.Clone(e.Addrs)
	e.Text = slices.Clone(e.Text)
	return e
}
