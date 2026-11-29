package jellyfin

import (
	"github.com/ygelfand/libcountertop/pkg/fetch"
	"github.com/ygelfand/libcountertop/pkg/runtime/product"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
	"github.com/ygelfand/libcountertop/pkg/settings/storage"
)

func Build(
	p product.Context,
	settings storage.Section[schema.Jellyfin],
	player PlayerOptions,
	device string,
) *Service {
	if player.HTTP == nil {
		player.HTTP = fetch.Client(0)
	}
	if player.Changed == nil {
		player.Changed = p.Redraw
	}
	s := New(Options{
		Settings: settings,
		Identity: Identity{Client: p.Name, Version: p.Version, Name: device},
		Device:   p.Screen,
		HTTP:     fetch.Client(callTime),
		Player:   player,
		Redraw:   p.Redraw,
	})
	p.Settings.Add(s.Settings())
	return s
}
