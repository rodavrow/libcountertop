package castreceiver

import (
	"slices"
	"sync"

	"github.com/ygelfand/libcountertop/pkg/media/cast"
)

type groups struct {
	kept cast.Kept

	mu     sync.Mutex
	joined []cast.MultizoneGroup
}

func newGroups(kept cast.Kept) *groups {
	g := &groups{kept: kept}
	var joined []cast.MultizoneGroup
	if kept.Load(&joined) {
		g.joined = joined
	}
	return g
}

func (g *groups) all() []cast.MultizoneGroup {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]cast.MultizoneGroup{}, g.joined...)
}

func (g *groups) join(group cast.MultizoneGroup) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	joined := slices.DeleteFunc(slices.Clone(g.joined), func(j cast.MultizoneGroup) bool {
		return j.UUID == group.UUID
	})
	joined = append(joined, group)
	if err := g.kept.Save(joined); err != nil {
		return err
	}
	g.joined = joined
	return nil
}

func (g *groups) leave(uuid string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	joined := slices.DeleteFunc(slices.Clone(g.joined), func(j cast.MultizoneGroup) bool {
		return j.UUID == uuid
	})
	if err := g.kept.Save(joined); err != nil {
		return err
	}
	g.joined = joined
	return nil
}
