package settings

import (
	"github.com/ygelfand/libcountertop/pkg/display/menu"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/media/castgroups"
	"github.com/ygelfand/libcountertop/pkg/say"
)

// SpeakerGroups is what the Speaker groups page reads and changes.
type SpeakerGroups interface {
	Multizone() bool
	SetMultizone(on bool)
	Link() string
	Groups() []castgroups.GroupState
}

func SpeakerGroupsPage(g SpeakerGroups) *shell.Page {
	return &shell.Page{Title: say.T("features.groups"), Build: func() ([]menu.Row, []func(int)) {
		on := g.Multizone()
		rows := []menu.Row{{
			Label: say.T("features.groups"),
			Hint:  say.T("features.groups.hint"),
			Kind:  menu.Toggle,
			On:    on,
		}}
		taps := []func(int){func(int) { g.SetMultizone(!on) }}
		if !on {
			return rows, taps
		}
		rows = append(
			rows,
			menu.Row{Label: say.T("cast.groups.google_home"), Value: linkLabel(g.Link())},
		)
		taps = append(taps, nil)
		groups := g.Groups()
		if len(groups) == 0 {
			rows = append(rows, menu.Row{Label: say.T("cast.groups.none"), Dim: true})
			return rows, append(taps, nil)
		}
		for _, s := range groups {
			rows = append(
				rows,
				menu.Row{Label: s.Name, Value: roleLabel(s), Hint: groupHint(s), Dim: !s.Member},
			)
			taps = append(taps, nil)
		}
		return rows, taps
	}}
}

func linkLabel(state string) string {
	switch state {
	case "linked":
		return say.T("cast.groups.link.linked")
	case "linked, network changed":
		return say.T("cast.groups.link.changed")
	case "not linked":
		return say.T("cast.groups.link.not_linked")
	}
	return say.T("cast.groups.link.off")
}

func roleLabel(s castgroups.GroupState) string {
	switch {
	case s.Leading:
		return say.T("cast.groups.role.leader")
	case s.Member:
		return say.T("cast.groups.role.member")
	}
	return say.T("cast.groups.role.none")
}

func groupHint(s castgroups.GroupState) string {
	led := ""
	if s.Leader != "" {
		led = say.F("cast.groups.led_by", map[string]any{"Name": s.Leader})
	}
	if !s.Member {
		return led
	}
	state := say.T("cast.groups.state.looking")
	switch {
	case s.Playing:
		state = say.T("cast.groups.state.playing")
	case s.Following:
		state = say.T("cast.groups.state.ready")
	}
	if led == "" {
		return state
	}
	return state + " · " + led
}
