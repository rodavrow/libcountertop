package alarm

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/runtime/component"
	"github.com/ygelfand/libcountertop/pkg/runtime/remember"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

var monday = time.Date(2026, 10, 12, 6, 0, 0, 0, time.UTC)

type rig struct {
	t      *testing.T
	store  *remember.Store
	alarms *Alarms
	now    time.Time

	mu     sync.Mutex
	chimes []float64
	events []string
	dawns  []Dawn
}

func newRig(t *testing.T) *rig {
	t.Helper()
	store, err := remember.Open(filepath.Join(t.TempDir(), "runtime.json"))
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{t: t, store: store, now: monday}
	r.alarms = r.build()
	r.alarms.Told.Listen(func(e component.Event) {
		r.mu.Lock()
		r.events = append(r.events, e.Name+":"+e.Data["why"])
		r.mu.Unlock()
	})
	r.alarms.Dawning.Listen(func(d Dawn) {
		r.mu.Lock()
		r.dawns = append(r.dawns, d)
		r.mu.Unlock()
	})
	t.Cleanup(func() { r.alarms.end() })
	return r
}

func (r *rig) build() *Alarms {
	return New(Options{
		Saved:   remember.NewSlot[[]Alarm](r.store, "alarms"),
		Snoozes: remember.NewSlot[map[string]time.Time](r.store, "alarm_snoozes"),
		Chime: func(_ schema.Chime, share float64) time.Duration {
			r.mu.Lock()
			r.chimes = append(r.chimes, share)
			r.mu.Unlock()
			return 0
		},
		Now:     func() time.Time { return r.now },
		Trusted: func() bool { return r.now.After(monday.AddDate(-1, 0, 0)) },
	})
}

func (r *rig) at(d time.Duration) {
	r.now = monday.Add(d)
	r.alarms.check(r.now)
}

func (r *rig) set(al Alarm) Alarm {
	r.t.Helper()
	if al.Volume == "" {
		al.Volume = VolumeStatic
	}
	saved, err := r.alarms.Set(al)
	if err != nil {
		r.t.Fatalf("Set(%+v) gave %v", al, err)
	}
	return saved
}

func (r *rig) heard() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.events)
}

func (r *rig) chimed() bool {
	for range 100 {
		r.mu.Lock()
		n := len(r.chimes)
		r.mu.Unlock()
		if n > 0 {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return false
}

func TestNextSkipsDaysNotChosen(t *testing.T) {
	al := Alarm{Hour: 7, Minute: 30, Days: Weekdays{time.Wednesday, time.Friday}}
	if got, want := al.Next(monday), monday.AddDate(0, 0, 2).Add(90*time.Minute); !got.Equal(want) {
		t.Errorf("Next(Monday 06:00) = %v, want Wednesday 07:30 (%v)", got, want)
	}
	once := Alarm{Hour: 5, Minute: 0}
	if got, want := once.Next(monday), monday.AddDate(0, 0, 1).Add(-time.Hour); !got.Equal(want) {
		t.Errorf("a one-off already past today: Next = %v, want tomorrow 05:00 (%v)", got, want)
	}
}

func TestRingsAtItsTimeAndAOneOffTurnsOff(t *testing.T) {
	r := newRig(t)
	al := r.set(Alarm{Name: "wake", Hour: 7, On: true})

	r.at(59 * time.Minute)
	if r.alarms.Ringing() {
		t.Fatal("ringing a minute early")
	}
	r.at(time.Hour)
	if !r.alarms.Ringing() {
		t.Fatal("not ringing at 07:00")
	}
	if !r.chimed() {
		t.Error("no chime while ringing")
	}
	if got := r.alarms.List()[0]; got.ID != al.ID || !got.On {
		t.Errorf("one-off while ringing = %+v, want it still on", got)
	}
	if !r.alarms.Stop() || r.alarms.Ringing() {
		t.Error("Stop did not stop the ringing")
	}
	if got := r.alarms.List()[0]; got.On {
		t.Errorf("one-off after Stop = %+v, want it turned off", got)
	}
	if got := r.heard(); !slices.Equal(
		got,
		[]string{EventRinging + ":", EventStopped + ":" + StoppedByHand},
	) {
		t.Errorf("events = %v", got)
	}
}

func TestARepeatingAlarmComesBackTheNextDay(t *testing.T) {
	r := newRig(t)
	r.set(Alarm{Hour: 7, On: true, Days: Weekdays{time.Monday, time.Tuesday}})
	r.at(time.Hour)
	r.alarms.Stop()

	if _, at, ok := r.alarms.Upcoming(); !ok || !at.Equal(monday.AddDate(0, 0, 1).Add(time.Hour)) {
		t.Errorf("after Monday's ring the next is %v (%v), want Tuesday 07:00", at, ok)
	}
	if !r.alarms.List()[0].On {
		t.Error("a repeating alarm turned itself off")
	}
}

func TestSnoozeSurvivesARestart(t *testing.T) {
	r := newRig(t)
	r.set(Alarm{Hour: 7, On: true, Snooze: 9 * time.Minute})
	r.at(time.Hour)
	if !r.alarms.Snooze() {
		t.Fatal("Snooze did not quiet the alarm")
	}

	r.alarms = r.build()
	id := r.alarms.List()[0].ID
	if until, ok := r.alarms.Snoozed(id); !ok || !until.Equal(monday.Add(69*time.Minute)) {
		t.Fatalf("after a restart Snoozed = %v %v, want 07:09", until, ok)
	}
	r.at(time.Hour + 9*time.Minute)
	if !r.alarms.Ringing() {
		t.Fatal("the snooze was lost across a restart")
	}
	if _, ok := r.alarms.Snoozed(id); ok {
		t.Error("the snooze outlived its ring")
	}
	if r.build().snoozed[id] != (time.Time{}) {
		t.Error("the finished snooze is still saved")
	}
}

func TestARehearsalLightsRingsAndLeaves(t *testing.T) {
	r := newRig(t)
	r.alarms.Rehearse(time.Minute, schema.WakeEmber, true)
	if !r.alarms.Dawn().Rising() {
		t.Fatal("a rehearsal with a light did not start the light")
	}
	if look, ok := r.alarms.Rehearsing(); !ok || look != schema.WakeEmber {
		t.Errorf("Rehearsing = %q %v, want ember", look, ok)
	}
	r.at(time.Minute)
	if !r.alarms.Ringing() || r.alarms.Dawn().Rising() {
		t.Fatal("the rehearsal did not ring at the end of its light")
	}
	if !r.alarms.Snooze() {
		t.Fatal("the rehearsal could not be snoozed")
	}
	r.at(time.Minute + 30*time.Second)
	if !r.alarms.Dawn().Rising() {
		t.Error("the light did not climb again during the snooze")
	}
	r.at(2 * time.Minute)
	if !r.alarms.Ringing() || !r.alarms.Stop() {
		t.Fatal("the snoozed rehearsal did not ring again")
	}
	if _, ok := r.alarms.Rehearsing(); ok {
		t.Error("the rehearsal outlived its stop")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.chimes) > 0 || len(r.events) > 0 {
		t.Errorf("a silent rehearsal chimed %v and told %v", r.chimes, r.events)
	}
	if len(r.alarms.List()) > 0 {
		t.Error("the rehearsal was saved as an alarm")
	}
}

func TestTheLightNeverDropsAsTheAlarmRings(t *testing.T) {
	r := newRig(t)
	r.set(Alarm{Hour: 7, On: true, Light: 10 * time.Minute})
	r.at(55 * time.Minute)
	var gaps int
	look := func() {
		al, ringing := r.alarms.Current()
		if !r.alarms.Dawn().Rising() && (!ringing || al.Light <= 0) {
			gaps++
		}
	}
	r.alarms.Dawning.Listen(func(Dawn) { look() })
	r.alarms.Changed.Listen(func(struct{}) { look() })
	r.at(time.Hour)
	if !r.alarms.Ringing() {
		t.Fatal("the alarm did not ring")
	}
	if gaps > 0 {
		t.Errorf("the light was neither rising nor ringing %d times as the alarm came due", gaps)
	}
}

func TestBrighteningSkipsToTheEndOfTheLight(t *testing.T) {
	r := newRig(t)
	r.set(Alarm{Hour: 7, On: true, Light: 10 * time.Minute})
	r.at(52 * time.Minute)
	r.alarms.Brighten()
	r.at(53 * time.Minute)
	if got := r.alarms.Dawn().Share(r.now); got != 1 {
		t.Errorf("after Brighten the light is at %v, want 1", got)
	}
	r.at(time.Hour)
	if !r.alarms.Ringing() {
		t.Error("the alarm did not ring after the light was skipped")
	}
}

func TestStoppingDuringTheLightDismissesThatMorning(t *testing.T) {
	r := newRig(t)
	daily := r.set(Alarm{
		Hour: 7, On: true, Light: 10 * time.Minute,
		Days: Weekdays{time.Monday, time.Tuesday},
	})
	once := r.set(Alarm{Hour: 7, Minute: 30, On: true, Light: 10 * time.Minute})
	r.at(55 * time.Minute)
	if !r.alarms.Stop() {
		t.Fatal("Stop during the light dismissed nothing")
	}
	if r.alarms.Dawn().Rising() {
		t.Error("the light stayed up after it was dismissed")
	}
	r.at(time.Hour)
	if r.alarms.Ringing() {
		t.Fatal("the dismissed alarm rang anyway")
	}
	r.at(85 * time.Minute)
	if !r.alarms.Stop() {
		t.Fatal("Stop during the one-off's light dismissed nothing")
	}
	for _, al := range r.alarms.List() {
		switch al.ID {
		case daily.ID:
			if !al.On {
				t.Error("dismissing a repeating alarm switched it off")
			}
		case once.ID:
			if al.On {
				t.Error("a dismissed one-off is still on")
			}
		}
	}
	r.at(25 * time.Hour)
	if !r.alarms.Ringing() {
		t.Error("the repeating alarm did not ring the next morning")
	}
	if got := r.heard(); !slices.Contains(got, EventStopped+":"+StoppedEarly) {
		t.Errorf("events %v, want a dismissed stop", got)
	}
}

func TestSnoozingDuringTheLightPushesThatMorningBack(t *testing.T) {
	r := newRig(t)
	al := r.set(Alarm{Hour: 7, On: true, Snooze: 9 * time.Minute, Light: 10 * time.Minute})
	r.at(52 * time.Minute)
	if !r.alarms.Snooze() {
		t.Fatal("Snooze during the light did nothing")
	}
	if r.alarms.Dawn().Rising() {
		t.Error("the light stayed up after a snooze")
	}
	if until, ok := r.alarms.Snoozed(al.ID); !ok || !until.Equal(monday.Add(69*time.Minute)) {
		t.Errorf("snoozed until %v %v, want 07:09", until, ok)
	}
	r.at(time.Hour)
	if r.alarms.Ringing() {
		t.Fatal("rang at the original time after a snooze")
	}
	if d := r.alarms.Dawn(); !d.From.Equal(monday.Add(time.Hour)) {
		t.Errorf("the light came back at %v, want 07:00", d.From)
	}
	r.at(69 * time.Minute)
	if !r.alarms.Ringing() {
		t.Error("did not ring at 07:09")
	}
}

func TestSnoozingARehearsalDuringItsLight(t *testing.T) {
	r := newRig(t)
	r.alarms.Rehearse(time.Minute, schema.WakeSunrise, true)
	r.at(30 * time.Second)
	if !r.alarms.Snooze() {
		t.Fatal("Snooze during the rehearsal's light did nothing")
	}
	r.at(2*time.Minute - time.Second)
	if r.alarms.Ringing() {
		t.Fatal("rang before the snoozed time")
	}
	r.at(2 * time.Minute)
	if !r.alarms.Ringing() {
		t.Error("the snoozed rehearsal did not ring")
	}
}

func TestStoppingARehearsalBeforeItRings(t *testing.T) {
	r := newRig(t)
	r.alarms.Rehearse(time.Minute, schema.WakeSunrise, true)
	if !r.alarms.Stop() {
		t.Fatal("Stop did not cancel the pending rehearsal")
	}
	if r.alarms.Dawn().Rising() {
		t.Error("the light stayed up after the rehearsal was cancelled")
	}
	r.at(time.Minute)
	if r.alarms.Ringing() {
		t.Error("a cancelled rehearsal rang")
	}
}

func TestASnoozeClimbsTheLightAgain(t *testing.T) {
	for _, tc := range []struct {
		name  string
		light time.Duration
		from  time.Duration
	}{
		{"over the whole snooze", 30 * time.Minute, time.Hour},
		{"over a light shorter than the snooze", 4 * time.Minute, 65 * time.Minute},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t)
			r.set(Alarm{Hour: 7, On: true, Snooze: 9 * time.Minute, Light: tc.light})
			r.at(time.Hour)
			if !r.alarms.Snooze() {
				t.Fatal("Snooze did not quiet the alarm")
			}
			r.at(tc.from + time.Second)
			d := r.alarms.Dawn()
			if !d.From.Equal(monday.Add(tc.from)) || !d.Until.Equal(monday.Add(69*time.Minute)) {
				t.Errorf("light %v to %v, want %v to 07:09", d.From, d.Until, monday.Add(tc.from))
			}
			if d.Full || d.Share(monday.Add(tc.from)) != 0 {
				t.Error("the light did not start again from dark")
			}
		})
	}
}

func TestAOneOffSurvivesBootingWithTheClockUnset(t *testing.T) {
	r := newRig(t)
	r.set(Alarm{Hour: 7, On: true})

	r.alarms = r.build()
	r.now = time.Unix(17, 0).UTC()
	r.alarms.check(r.now)

	r.at(30 * time.Minute)
	if !r.alarms.List()[0].On {
		t.Fatal("the one-off was switched off once the clock was set")
	}
	r.at(time.Hour)
	if !r.alarms.Ringing() {
		t.Error("the one-off did not ring at 07:00 after the clock was set")
	}
}

func TestSettingATimeJustPastDoesNotRing(t *testing.T) {
	r := newRig(t)
	r.at(time.Hour + 20*time.Second)
	r.set(Alarm{Hour: 7, On: true})
	r.at(time.Hour + 21*time.Second)
	if r.alarms.Ringing() {
		t.Error("an alarm set for 07:00 at 07:00:20 rang straight away")
	}
}

func TestSnoozeRingsAgainLater(t *testing.T) {
	r := newRig(t)
	r.set(Alarm{Hour: 7, On: true, Snooze: 9 * time.Minute})
	r.at(time.Hour)
	if !r.alarms.Snooze() || r.alarms.Ringing() {
		t.Fatal("Snooze did not quiet the alarm")
	}
	r.at(time.Hour + 8*time.Minute)
	if r.alarms.Ringing() {
		t.Fatal("rang again before the snooze was up")
	}
	if until, ok := r.alarms.Snoozed(
		r.alarms.List()[0].ID,
	); !ok ||
		!until.Equal(monday.Add(69*time.Minute)) {
		t.Errorf("Snoozed = %v %v, want 07:09", until, ok)
	}
	if !r.alarms.List()[0].On {
		t.Error("a snoozed one-off shows as off")
	}
	r.at(time.Hour + 9*time.Minute)
	if !r.alarms.Ringing() {
		t.Error("did not ring again when the snooze was up")
	}
	r.alarms.Stop()
	if r.alarms.List()[0].On {
		t.Error("a one-off stayed on after its snoozed ring was stopped")
	}
}

func TestAMissedOneOffTurnsOff(t *testing.T) {
	r := newRig(t)
	r.set(Alarm{Hour: 7, On: true})
	r.at(time.Hour + 10*time.Minute)
	if r.alarms.Ringing() {
		t.Error("rang ten minutes late")
	}
	if r.alarms.List()[0].On {
		t.Error("a one-off missed while the device was busy stayed on")
	}
}

func TestASilentOneOffTurnsOffAtOnce(t *testing.T) {
	r := newRig(t)
	r.set(Alarm{Hour: 7, On: true, Volume: VolumeSilent})
	r.at(time.Hour)
	if r.alarms.List()[0].On {
		t.Error("a silent one-off stayed on after telling Home Assistant")
	}
}

func TestSnoozeOffCannotSnooze(t *testing.T) {
	r := newRig(t)
	r.set(Alarm{Hour: 7, On: true})
	r.at(time.Hour)
	if r.alarms.Snooze() {
		t.Error("an alarm with snooze off snoozed")
	}
	if !r.alarms.Ringing() {
		t.Error("a refused snooze stopped the ringing")
	}
}

func TestSilentOnlyTellsHomeAssistant(t *testing.T) {
	r := newRig(t)
	r.set(Alarm{Hour: 7, On: true, Volume: VolumeSilent})
	r.at(time.Hour)
	if r.alarms.Ringing() {
		t.Error("a silent alarm is ringing")
	}
	if got := r.heard(); !slices.Equal(got, []string{EventRinging + ":"}) {
		t.Errorf("events = %v, want only the ringing event", got)
	}
}

func TestWakeLightRisesBeforeTheAlarm(t *testing.T) {
	r := newRig(t)
	r.set(Alarm{Hour: 7, On: true, Light: 20 * time.Minute})

	r.at(39 * time.Minute)
	if len(r.dawns) != 0 {
		t.Fatalf("dawn began 21 minutes early: %+v", r.dawns)
	}
	r.at(45 * time.Minute)
	if len(r.dawns) != 1 || !r.dawns[0].Rising() {
		t.Fatalf("dawns = %+v, want one rising", r.dawns)
	}
	if got := r.dawns[0].Share(r.now); got < 0.24 || got > 0.26 {
		t.Errorf("five minutes into a twenty minute dawn the share is %.2f, want 0.25", got)
	}
	r.at(time.Hour)
	if last := r.dawns[len(r.dawns)-1]; last.Rising() {
		t.Error("the dawn did not end when the alarm rang")
	}
}

func TestGentleVolumeRises(t *testing.T) {
	al := Alarm{Volume: VolumeGentle, Ramp: time.Minute}
	if got := al.share(0); got != gentlest {
		t.Errorf("share at the start = %v, want %v", got, gentlest)
	}
	if got := al.share(30 * time.Second); got < 0.54 || got > 0.56 {
		t.Errorf("share halfway = %v, want 0.55", got)
	}
	if got := al.share(2 * time.Minute); got != 1 {
		t.Errorf("share after the ramp = %v, want 1", got)
	}
	if got := (Alarm{Volume: VolumeStatic}).share(0); got != 1 {
		t.Errorf("static share = %v, want 1", got)
	}
}

func TestAlarmsSurviveARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime.json")
	store, err := remember.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	first := New(Options{
		Saved:   remember.NewSlot[[]Alarm](store, "alarms"),
		Snoozes: remember.NewSlot[map[string]time.Time](store, "alarm_snoozes"),
	})
	want, err := first.Set(Alarm{
		Name: "gym", Hour: 5, Minute: 45, Days: Weekdays{time.Monday, time.Thursday},
		On: true, Sound: schema.ChimeRise, Snooze: 5 * time.Minute,
		Volume: VolumeGentle, Ramp: 90 * time.Second, Light: 15 * time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}

	again, err := remember.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	got := New(Options{
		Saved:   remember.NewSlot[[]Alarm](again, "alarms"),
		Snoozes: remember.NewSlot[map[string]time.Time](again, "alarm_snoozes"),
	}).List()
	if len(got) != 1 || !equal(got[0], want) {
		t.Errorf("after reopening: %+v, want %+v", got, want)
	}
}

func TestHomeAssistantSeesPlainFields(t *testing.T) {
	raw, err := json.Marshal(Alarm{
		ID: "a1", Hour: 6, Minute: 5, Days: Weekdays{time.Saturday, time.Sunday},
		Volume: VolumeStatic, Snooze: 9 * time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	if fields["time"] != "06:05" || fields["snooze_minutes"] != 9.0 {
		t.Errorf("fields = %v", fields)
	}
	if days, _ := fields["days"].([]any); len(days) != 2 || days[0] != "sun" || days[1] != "sat" {
		t.Errorf("days = %v, want [sun sat]", fields["days"])
	}
}

func TestCheckRefusesWhatCannotBe(t *testing.T) {
	for name, al := range map[string]Alarm{
		"hour 24":     {Hour: 24, Volume: VolumeStatic},
		"long snooze": {Volume: VolumeStatic, Snooze: 2 * time.Hour},
		"no volume":   {},
		"short ramp":  {Volume: VolumeGentle, Ramp: 5 * time.Second},
		"long dawn":   {Volume: VolumeStatic, Light: time.Hour},
	} {
		if err := al.Check(); err == nil {
			t.Errorf("%s: Check passed", name)
		}
	}
	if err := (Alarm{Volume: VolumeGentle, Ramp: MinRamp}).Check(); err != nil {
		t.Errorf("a valid alarm: %v", err)
	}
}

func equal(a, b Alarm) bool {
	return a.ID == b.ID && a.Name == b.Name && a.Hour == b.Hour && a.Minute == b.Minute &&
		slices.Equal(a.Days, b.Days) && a.On == b.On && a.Sound == b.Sound &&
		a.Snooze == b.Snooze && a.Volume == b.Volume && a.Ramp == b.Ramp && a.Light == b.Light
}
