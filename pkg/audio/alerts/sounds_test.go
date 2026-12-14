package alerts

import (
	"slices"
	"testing"

	"github.com/ygelfand/libcountertop/pkg/audio/tone"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type kept struct{ at schema.Alerts }

func (k *kept) Read() schema.Alerts { return k.at }
func (k *kept) Update(change func(*schema.Alerts)) error {
	change(&k.at)
	return nil
}

func TestOnlyTheToneRowsHaveSounds(t *testing.T) {
	at := schema.DefaultAlerts()
	var played []tone.Sound
	a := New(&kept{at: at}, 0, nil, func(s tone.Sound, _ float64) { played = append(played, s) })

	snd, ok := a.SettingSound("timer")
	if !ok || !slices.Equal(snd.Notes, tone.Wake(at.Timer)) {
		t.Errorf("timer sounds %v, %v; want the %s notes", snd.Notes, ok, at.Timer)
	}
	for _, name := range []string{"ring_for", "wake", "nothing"} {
		if _, ok := a.SettingSound(name); ok {
			t.Errorf("%s has a sound", name)
		}
		a.PreviewSetting(name)
	}
	if len(played) != 0 {
		t.Errorf("rows without sounds played %d", len(played))
	}
	a.PreviewSetting("alert")
	if len(played) != 1 {
		t.Errorf("previewing alert played %d sounds, want one", len(played))
	}
}
