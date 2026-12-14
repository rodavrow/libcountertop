package castgroups

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/cast"
	"github.com/ygelfand/libcountertop/pkg/network/mdnswatch"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
)

const packetMost = 2048

type running struct {
	m      *Member
	cancel context.CancelFunc
}

type Groups struct {
	cfg     Config
	epoch   time.Time
	zone    *mdnswatch.Watcher
	devices *mdnswatch.Watcher

	mu      sync.Mutex
	ctx     context.Context
	want    []cast.MultizoneGroup
	members map[string]running
	sources map[netip.Addr]*Member
}

func NewGroups(cfg Config) *Groups {
	return &Groups{
		cfg:     cfg,
		epoch:   time.Now(),
		zone:    mdnswatch.New(cast.ZoneServiceType),
		devices: mdnswatch.New(cast.ServiceType),
		members: map[string]running{},
		sources: map[netip.Addr]*Member{},
	}
}

func (g *Groups) Follow(groups []cast.MultizoneGroup) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.want = slices.Clone(groups)
	g.apply()
}

func (g *Groups) apply() {
	if g.ctx == nil {
		return
	}
	for uuid, r := range g.members {
		wanted := slices.ContainsFunc(g.want, func(w cast.MultizoneGroup) bool {
			return w.UUID == uuid
		})
		if !wanted {
			r.cancel()
			delete(g.members, uuid)
			for addr, m := range g.sources {
				if m == r.m {
					delete(g.sources, addr)
				}
			}
			slog.Info("cast group left", "group", uuid)
		}
	}
	for _, w := range g.want {
		if _, ok := g.members[w.UUID]; ok {
			continue
		}
		ctx, cancel := context.WithCancel(g.ctx)
		m := NewMember(w.UUID, g.epoch, g.cfg)
		m.name = w.Name
		m.zone = g.zone
		g.members[w.UUID] = running{m: m, cancel: cancel}
		safe.Go("cast group "+w.UUID, func() { m.Run(ctx) })
	}
}

func (g *Groups) Report(level float32, muted bool) {
	g.mu.Lock()
	members := make([]*Member, 0, len(g.members))
	for _, r := range g.members {
		members = append(members, r.m)
	}
	g.mu.Unlock()
	for _, m := range members {
		m.report(Volume{Level: level, Muted: muted})
	}
}

func (g *Groups) from(addr netip.Addr) *Member {
	g.mu.Lock()
	defer g.mu.Unlock()
	if m, ok := g.sources[addr]; ok {
		return m
	}
	for _, r := range g.members {
		if leader, ok := r.m.Leader(); ok && leader == addr {
			return r.m
		}
	}
	return nil
}

func (g *Groups) carrying(stream uint32) []*Member {
	g.mu.Lock()
	defer g.mu.Unlock()
	var ms []*Member
	for _, r := range g.members {
		if _, ok := r.m.Leader(); ok && r.m.keys.block(stream) != nil {
			ms = append(ms, r.m)
		}
	}
	return ms
}

func (g *Groups) deliver(addr netip.Addr, b []byte, now time.Time) error {
	if m := g.from(addr); m != nil {
		return m.Packet(b, now)
	}
	p, err := ParsePacket(b)
	if err != nil {
		return err
	}
	last := ErrNoKey
	for _, m := range g.carrying(p.Stream) {
		if last = m.Packet(b, now); last == nil {
			g.mu.Lock()
			g.sources[addr] = m
			g.mu.Unlock()
			leader, _ := m.Leader()
			slog.Info("cast group audio source", "group", m.group, "leader", leader, "source", addr)
			return nil
		}
	}
	return last
}

func (g *Groups) answer(conn net.PacketConn) {
	buf := make([]byte, syncPacketSize)
	for {
		n, from, err := conn.ReadFrom(buf)
		if err != nil {
			return
		}
		if r, ok := Respond(buf[:n], time.Since(g.epoch)); ok {
			_, _ = conn.WriteTo(r, from)
		}
	}
}

func (g *Groups) Run(ctx context.Context) error {
	conn, err := net.ListenPacket("udp", ":"+strconv.Itoa(AudioPort))
	if err != nil {
		return fmt.Errorf("castgroups: listening for group audio: %w", err)
	}
	timeSync, err := net.ListenPacket("udp", ":"+strconv.Itoa(cast.ZonePort))
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("castgroups: listening for time sync: %w", err)
	}
	safe.Go("cast zone watch", func() { _ = g.zone.Run(ctx) })
	safe.Go("cast device watch", func() { _ = g.devices.Run(ctx) })
	g.mu.Lock()
	g.ctx = ctx
	g.apply()
	g.mu.Unlock()
	safe.Go("cast group sockets close", func() {
		<-ctx.Done()
		_ = conn.Close()
		_ = timeSync.Close()
	})
	safe.Go("cast group time sync answers", func() { g.answer(timeSync) })

	buf := make([]byte, packetMost)
	var refused int
	for {
		n, from, err := conn.ReadFrom(buf)
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return nil
			}
			return fmt.Errorf("castgroups: group audio: %w", err)
		}
		addr, ok := netip.AddrFromSlice(from.(*net.UDPAddr).IP)
		if !ok {
			continue
		}
		if err := g.deliver(addr.Unmap(), buf[:n], time.Now()); err != nil {
			refused++
			if refused%500 == 1 {
				slog.Debug("cast group audio refused", "from", from, "refused", refused, "err", err)
			}
		}
	}
}
