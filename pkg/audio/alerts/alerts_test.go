package alerts

import (
	"reflect"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/audio/tone"
	setting "github.com/ygelfand/libcountertop/pkg/settings"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

func TestALongToneFinishesBeforeItRingsAgain(t *testing.T) {
	short := tone.Sound{Notes: []tone.Note{{Ms: 300}}}
	if got := repeatAfter(short); got != repeatEvery {
		t.Errorf("a 300 ms tone repeats after %v, want %v", got, repeatEvery)
	}
	long := tone.Sound{Clip: make([]int16, 60*16000), Rate: 16000, Channels: 1}
	if got, want := repeatAfter(long), 60*time.Second+repeatGap; got != want {
		t.Errorf("a 60 s tone repeats after %v, want %v", got, want)
	}
}

func TestTimerTableExcludesMessageControls(t *testing.T) {
	table := TimerTable(
		func() []setting.Option { return []setting.Option{{Value: "tone:bell", Label: "Bell"}} },
	)
	var names []string
	for _, row := range table.Rows() {
		names = append(names, row.Name)
	}
	if !reflect.DeepEqual(names, []string{"timer", "ring_for"}) {
		t.Fatalf("timer controls = %v", names)
	}
	var at schema.Alerts
	if err := table.MustRow("timer").Write(&at, "tone:bell"); err != nil {
		t.Fatal(err)
	}
	if at.Timer != schema.CustomChime("bell") {
		t.Errorf("timer = %q", at.Timer)
	}
	for _, name := range []string{"info", "success", "warning", "alert"} {
		if _, ok := table.Find(name); ok {
			t.Errorf("timer table includes %s", name)
		}
	}
}
