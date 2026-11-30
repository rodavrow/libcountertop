package streamhub

import (
	"github.com/ygelfand/libcountertop/pkg/fetch"
	"github.com/ygelfand/libcountertop/pkg/runtime/product"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
	"github.com/ygelfand/libcountertop/pkg/settings/storage"
)

func Build(
	p product.Context,
	settings storage.Section[schema.StreamHub],
	player PlayerOptions,
) *Service {
	if player.Changed == nil {
		player.Changed = p.Redraw
	}
	s := New(Options{
		Settings: settings,
		Device:   p.Screen,
		HTTP:     fetch.Client(0),
		Player:   player,
		Redraw:   p.Redraw,
	})
	p.Settings.Add(s.Settings())
	return s
}
