package castreceiver

import (
	"slices"
	"testing"

	"github.com/ygelfand/libcountertop/pkg/media/castgroups"
)

func TestZoneMessagesAreNamedByWhatTheyCarry(t *testing.T) {
	c, err := castgroups.ParseControl(
		castgroups.Connect{Group: "g", LeaderTimeSync: true}.Marshal(),
	)
	if err != nil {
		t.Fatal(err)
	}
	if got := kinds(c); !slices.Equal(got, []string{"connect"}) {
		t.Errorf("kinds %v", got)
	}
	if got := kinds(castgroups.Control{}); !slices.Equal(got, []string{"other"}) {
		t.Errorf("empty message kinds %v", got)
	}
}
