package dialreceiver

import (
	"testing"

	"github.com/ygelfand/libcountertop/pkg/say"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type section[T any] struct{ v T }

func (s *section[T]) Read() T { return s.v }

func (s *section[T]) Update(change func(*T)) error {
	change(&s.v)
	return nil
}

func TestTheToggleIsReadAndWritten(t *testing.T) {
	var d schema.Dial
	row := NewTable().MustRow("enabled")
	if err := row.Write(&d, "on"); err != nil || !d.Enabled {
		t.Fatalf("on: %v %v", err, d.Enabled)
	}
	if row.Read(&d) != "on" {
		t.Errorf("read %q", row.Read(&d))
	}
	if err := row.Write(&d, "maybe"); err == nil {
		t.Error("took maybe")
	}
}

func TestTheDialEntryIsNamedApartFromCast(t *testing.T) {
	r := New(Options{
		Settings: &section[schema.Dial]{},
		Name:     func() string { return "Kitchen" },
	})
	if got := r.device().Name; got != "Kitchen-yt" {
		t.Errorf("listed as %q", got)
	}
}

func TestTheToggleHasItsText(t *testing.T) {
	for _, key := range []string{
		"dial.group.youtube",
		"dial.setting.enabled",
		"dial.setting.enabled.help",
	} {
		if say.Missing(key) {
			t.Errorf("no text for %s", key)
		}
	}
}

func TestTheLoungeKeepsItsScreensInTheDialSection(t *testing.T) {
	dial := &section[schema.Dial]{v: schema.Dial{Device: "d0"}}
	cast := &section[schema.Cast]{v: schema.Cast{YouTube: schema.YouTube{Skip: []string{"intro"}}}}
	r := New(Options{Settings: dial, Cast: cast, Prefix: "test"})
	p := r.preferences()

	got := p.Settings().YouTube
	if got.Device != "d0" || got.OnDemand || len(got.Skip) != 1 || got.Skip[0] != "intro" {
		t.Errorf("settings %+v", got)
	}
	if err := p.SaveScreens("d1", "m1", "v1", "t1"); err != nil {
		t.Fatal(err)
	}
	if dial.v.Device != "d1" || dial.v.Music != "m1" || dial.v.Video != "v1" || dial.v.TV != "t1" {
		t.Errorf("saved %+v", dial.v)
	}
	if cast.v.Receiver {
		t.Error("touched the cast section")
	}
}
