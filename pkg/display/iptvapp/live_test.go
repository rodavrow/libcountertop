package iptvapp

import (
	"testing"

	"github.com/ygelfand/libcountertop/pkg/media/xtream"
)

func named(names ...string) []xtream.Channel {
	out := make([]xtream.Channel, len(names))
	for i, n := range names {
		out[i] = xtream.Channel{Name: n}
	}
	return out
}

func TestSharedPrefix(t *testing.T) {
	for _, tc := range []struct {
		names []string
		want  string
	}{
		{[]string{"USA | NICK JR", "USA | NICKTOONS"}, "USA |"},
		{[]string{"UK: BBC One", "UK: ITV"}, "UK:"},
		{[]string{"USA | A&E", "CA | CTV"}, ""},
		{[]string{"USA | NBC | EAST", "USA | NBC | WEST"}, "USA | NBC |"},
		{[]string{"USA | NBC", "USA |"}, ""},
		{[]string{"CNN", "CNBC"}, ""},
		{[]string{"USA | A&E"}, ""},
	} {
		if got := sharedPrefix(named(tc.names...)); got != tc.want {
			t.Errorf("sharedPrefix(%q) = %q, want %q", tc.names, got, tc.want)
		}
	}
	if got := shown("USA | NICK JR", "USA |"); got != "NICK JR" {
		t.Errorf("shown = %q, want NICK JR", got)
	}
}
