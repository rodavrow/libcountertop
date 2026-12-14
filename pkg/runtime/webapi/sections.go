package webapi

import (
	"slices"
	"strings"

	"github.com/ygelfand/libcountertop/pkg/say"
	setting "github.com/ygelfand/libcountertop/pkg/settings"
)

// Tiers are the web page's top-level headings, in order.
const (
	tierGeneral      = "settings.tier.general"
	tierInterface    = "settings.tier.interface"
	tierVoice        = "settings.tier.voice"
	tierApplications = "settings.tier.applications"
)

type section struct {
	label   string
	tier    string
	domains []string
}

var sections = []section{
	{"settings.network", tierGeneral, []string{"network", "certs", "access"}},
	{
		"settings.connectivity",
		tierGeneral,
		[]string{"bluetooth", "media", "rtsp", "cast", "dial", "call"},
	},
	{"settings.volume", tierGeneral, []string{"feedback", "microphone", "speaker"}},
	{"alerts.page", tierGeneral, []string{"alerts"}},
	{"settings.camera", tierGeneral, []string{"camera"}},
	{systemSection, tierGeneral, []string{"diag", "update"}},

	{"settings.display", tierInterface, []string{
		"screen", "clock", "idle", "visual", "poster", "photos", "weather", "cameras",
		"doorbell", "homealarm", "thermostat", "presence",
	}},
	{"home.title", tierInterface, []string{"home", "lovelace"}},
	{"appsections.title", tierInterface, []string{"apps", "appsections"}},
	{"customdashboards.title", tierInterface, []string{"customdashboards"}},

	{"voice.title", tierVoice, []string{"voice"}},
	{"settings.assistants", tierVoice, []string{"assistants", "ring"}},

	{"settings.features", tierApplications, []string{
		"youtube", "tv", "calendar", "todo", "mealie", "jellyfin", "twitch", "webapp",
		"streamhub",
	}},
}

const systemSection = "settings.system"

// split sends some of a domain's fields, by name prefix, to another section: a
// service's settings sit with the services while the rest stay where they were.
type split struct {
	prefix  string
	section string
}

var splits = map[string][]split{
	"photos": {
		{"immich.", "settings.features"},
		{"google.", "settings.features"},
	},
}

// fieldSection is where a field shows: its domain's section, unless a split claims it.
func fieldSection(domain, name string) string {
	for _, sp := range splits[domain] {
		if strings.HasPrefix(name, sp.prefix) {
			return sp.section
		}
	}
	_, key := sectionOf(domain)
	return key
}

func orderOf(label string) int {
	for i, s := range sections {
		if s.label == label {
			return i
		}
	}
	return len(sections)
}

// note is shown under a section's title. onRestart keeps it to while a restart is pending,
// for a note that says changes wait on one.
type note struct {
	key       string
	onRestart bool
}

// notes are by the section's label; a note with no words is left out.
var notes = map[string]note{
	"customdashboards.title": {key: "customdashboards.note", onRestart: true},
}

func noteOf(key string) (text string, onRestart bool) {
	n, ok := notes[key]
	if !ok || say.Missing(n.key) {
		return "", false
	}
	return say.T(n.key), n.onRestart
}

func placed(domain string) (int, string, bool) {
	for i, s := range sections {
		if slices.Contains(s.domains, domain) {
			return i, s.label, true
		}
	}
	return 0, "", false
}

// tierOf is the heading a section sits under; an unplaced one sits with System.
func tierOf(label string) string {
	for _, s := range sections {
		if s.label == label {
			return s.tier
		}
	}
	return tierGeneral
}

func sectionOf(domain string) (int, string) {
	if order, key, ok := placed(domain); ok {
		return order, key
	}
	return len(sections), systemSection
}

func Unplaced(r *setting.Registry) []string {
	var out []string
	for _, b := range r.All() {
		if _, _, ok := placed(b.Domain()); !ok {
			out = append(out, b.Domain())
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
