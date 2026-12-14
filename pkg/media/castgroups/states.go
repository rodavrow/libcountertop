package castgroups

import (
	"context"
	"slices"
	"strings"
	"sync"

	"github.com/ygelfand/libcountertop/pkg/network/mdnswatch"
)

// GroupState is one speaker group as this device sees it.
type GroupState struct {
	UUID      string
	Name      string
	Leader    string
	Member    bool
	Leading   bool
	Following bool
	Playing   bool
}

// States lists every group advertised on the network and every group this device belongs to.
func (g *Groups) States() []GroupState {
	self := ""
	if g.cfg.Identity != nil {
		self = g.cfg.Identity().UDN
	}
	names := deviceNames(g.devices.Entries())
	byUUID := map[string]*GroupState{}
	state := func(uuid string) *GroupState {
		s, ok := byUUID[uuid]
		if !ok {
			s = &GroupState{UUID: uuid}
			byUUID[uuid] = s
		}
		return s
	}
	for _, e := range g.zone.Entries() {
		for uuid, n := range zoneGroups(e.Text) {
			s := state(uuid)
			if s.Name == "" {
				s.Name = zoneGroupName(e.Text, uuid)
			}
			if n&actingLeader == 0 {
				continue
			}
			if e.Instance == self {
				s.Leading = true
				continue
			}
			s.Leader = names[udnKey(e.Instance)]
		}
	}
	g.mu.Lock()
	for _, w := range g.want {
		s := state(w.UUID)
		s.Member = true
		if w.Name != "" {
			s.Name = w.Name
		}
		if r, ok := g.members[w.UUID]; ok {
			_, s.Following = r.m.Leader()
			s.Playing = r.m.isPlaying()
		}
	}
	g.mu.Unlock()
	out := make([]GroupState, 0, len(byUUID))
	for _, s := range byUUID {
		out = append(out, *s)
	}
	slices.SortFunc(out, func(a, b GroupState) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out
}

// Sweep browses for speaker groups and cast devices now.
func (g *Groups) Sweep(ctx context.Context) {
	var wg sync.WaitGroup
	wg.Go(func() { g.devices.Sweep(ctx) })
	g.zone.Sweep(ctx)
	wg.Wait()
}

func zoneGroupName(text []string, uuid string) string {
	for _, t := range text {
		key, rest, ok := strings.Cut(t, "=")
		if !ok || key != uuid {
			continue
		}
		_, name, _ := strings.Cut(rest, "|")
		return name
	}
	return ""
}

func deviceNames(entries []mdnswatch.Entry) map[string]string {
	names := map[string]string{}
	for _, e := range entries {
		var id, fn string
		for _, t := range e.Text {
			k, v, _ := strings.Cut(t, "=")
			switch k {
			case "id":
				id = v
			case "fn":
				fn = v
			}
		}
		if id != "" && fn != "" {
			names[udnKey(id)] = fn
		}
	}
	return names
}

func udnKey(id string) string {
	return strings.ToLower(strings.ReplaceAll(id, "-", ""))
}
