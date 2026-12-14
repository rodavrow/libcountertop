package castreceiver

import (
	"testing"

	"github.com/ygelfand/libcountertop/pkg/media/cast"
)

func TestJoinedGroupsSurviveAReload(t *testing.T) {
	dir := t.TempDir()
	g := newGroups(store(dir)("multizone"))
	if err := g.join(cast.MultizoneGroup{UUID: "a", Name: "one"}); err != nil {
		t.Fatal(err)
	}
	if err := g.join(cast.MultizoneGroup{UUID: "b", Name: "two"}); err != nil {
		t.Fatal(err)
	}
	if err := g.join(cast.MultizoneGroup{UUID: "a", Name: "renamed"}); err != nil {
		t.Fatal(err)
	}
	if err := g.leave("b"); err != nil {
		t.Fatal(err)
	}
	again := newGroups(store(dir)("multizone")).all()
	if len(again) != 1 || again[0].UUID != "a" || again[0].Name != "renamed" {
		t.Errorf("reloaded %+v", again)
	}
}

func TestWithoutForecastTheDeviceOffersNoGroups(t *testing.T) {
	e := cast.NewEureka(cast.Device{Name: "kitchen"}, "maker", "1")
	e.Multizone.Groups = []cast.MultizoneGroup{{UUID: "a", Name: "one"}}
	withoutGroups(&e)
	c := e.DeviceInfo.Capabilities
	if c.MultizoneSupported || c.CloudGroupsSupported || c.SetGroupAudioDelaySupported {
		t.Errorf("capabilities %+v", c)
	}
	if e.Multizone.Groups == nil || len(e.Multizone.Groups) != 0 {
		t.Errorf("groups %+v", e.Multizone.Groups)
	}
}
