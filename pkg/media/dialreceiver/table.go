package dialreceiver

import (
	"github.com/ygelfand/libcountertop/pkg/say"
	setting "github.com/ygelfand/libcountertop/pkg/settings"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type (
	Setting  = setting.Setting[schema.Dial]
	Table    = setting.Table[schema.Dial]
	Controls = setting.Controls[schema.Dial]
)

const Group = setting.Group("YouTube")

func NewTable() *Table {
	var t *Table
	t = setting.NewTable("dial", []setting.Group{Group}, []Setting{{
		Name: "enabled", Group: Group, Icon: "mdi:youtube", Kind: setting.Toggle,
		Read: func(d *schema.Dial) string { return setting.OnOff(d.Enabled) },
		Write: func(d *schema.Dial, v string) error {
			on, ok := setting.Boolean(v)
			if !ok {
				return t.MustRow("enabled").Bad(v, "on or off")
			}
			d.Enabled = on
			return nil
		},
	}, {
		Name: "keep_playing", Group: Group, Icon: "mdi:play-circle-outline", Kind: setting.Toggle,
		Read: func(d *schema.Dial) string { return setting.OnOff(d.KeepPlaying) },
		Write: func(d *schema.Dial, v string) error {
			on, ok := setting.Boolean(v)
			if !ok {
				return t.MustRow("keep_playing").Bad(v, "on or off")
			}
			d.KeepPlaying = on
			return nil
		},
	}}, setting.Messages{Text: say.T, Missing: say.Missing})
	return t
}
