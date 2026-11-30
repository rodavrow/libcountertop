package webapp

import (
	"github.com/ygelfand/libcountertop/pkg/say"
	setting "github.com/ygelfand/libcountertop/pkg/settings"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

const Group setting.Group = "WebApp"

const (
	textMost = 1024
	nameMost = 40
	iconMost = 64
)

type (
	Setting = setting.Setting[schema.WebApp]
	Table   = setting.Table[schema.WebApp]
)

func NewTable() *Table {
	return setting.NewTable("webapp", []setting.Group{Group}, []Setting{
		setting.Words(
			Setting{Name: "name", Group: Group, Icon: "mdi:rename"},
			nameMost,
			func(c *schema.WebApp) *string { return &c.Name },
		),
		setting.Words(
			Setting{Name: "url", Group: Group, Icon: "mdi:web"},
			textMost,
			func(c *schema.WebApp) *string { return &c.URL },
		),
		setting.Words(
			Setting{Name: "icon", Group: Group, Icon: "mdi:shape"},
			iconMost,
			func(c *schema.WebApp) *string { return &c.Icon },
		),
		setting.Count(Setting{
			Name:   "scale",
			Group:  Group,
			Icon:   "mdi:magnify-scan",
			Slider: true,
			Min:    schema.WebAppScaleMin,
			Max:    schema.WebAppScaleMax,
			Unit:   "%",
		}, func(c *schema.WebApp) *int { return &c.Scale }),
	}, setting.Messages{Text: say.T, Missing: say.Missing})
}
