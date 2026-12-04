package avatar

import (
	"errors"
	"testing"

	display "github.com/ygelfand/libcountertop/pkg/display/geometry"
	"github.com/ygelfand/libcountertop/pkg/media/rtc"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

func (s *fakeScreen) Cover(on bool) { s.mu.Lock(); s.cover = on; s.mu.Unlock() }

func (s *fakeScreen) covers() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cover
}

func shownAcross(t *testing.T, r *rig, above bool) {
	t.Helper()
	r.connect(t)
	r.a.Showing(0)
	r.peer().show(rtc.Frame{Key: true})
	if !r.a.Place(0, display.Rect{W: 1280, H: 800}, above) {
		t.Fatal("the avatar was not placed")
	}
}

func TestTheFillSwitchIsOnTheMainDeviceAndStartsOff(t *testing.T) {
	r := newRig(t, always())

	ents := r.a.DeviceEntities()

	if len(ents) != 2 {
		t.Fatalf("%d device entities, want 2", len(ents))
	}
	b := baseOf(ents[1])
	if b.Name != "Avatar fill screen" || b.ObjectID != "avatar_fill_screen" || b.DeviceID != 0 {
		t.Errorf("name %q, object id %q, device %d", b.Name, b.ObjectID, b.DeviceID)
	}
	if r.a.fill.Get() {
		t.Error("the fill switch is on before it was ever set")
	}
}

func TestTurningTheFillSwitchOnSavesIt(t *testing.T) {
	r := newRig(t, always())

	r.a.fill.OnCommand(true)

	if !r.m.Read().AvatarFill || !r.a.fill.Get() {
		t.Errorf("saved %v, shown %v, want both on", r.m.Read().AvatarFill, r.a.fill.Get())
	}
}

func TestAFillSwitchThatCannotBeSavedStaysOff(t *testing.T) {
	r := newRig(t, always())
	r.m.fail = errors.New("disk full")

	r.a.fill.OnCommand(true)

	if r.a.fill.Get() {
		t.Error("the switch shows on though nothing was saved")
	}
}

func TestRestoreShowsTheSavedFillSetting(t *testing.T) {
	r := newRig(t, always())
	r.m.wake.AvatarFill = true

	r.a.Restore(r.m.Read().Words)

	if !r.a.fill.Get() {
		t.Error("the fill switch is off though the saved setting is on")
	}
}

func TestAnAvatarAcrossTheScreenCoversItWhenFillIsOn(t *testing.T) {
	r := newRig(t, always())
	r.m.wake.AvatarFill = true

	shownAcross(t, r, false)

	if !r.scr.covers() {
		t.Error("the avatar leaves strips though fill is on")
	}
}

func TestAnAvatarAcrossTheScreenKeepsItsWholePictureWhenFillIsOff(t *testing.T) {
	r := newRig(t, always())

	shownAcross(t, r, false)

	if r.scr.covers() {
		t.Error("the avatar is cropped though fill is off")
	}
}

func TestAnAvatarInAPanelKeepsItsWholePictureWhenFillIsOn(t *testing.T) {
	r := newRig(t, always())
	r.m.wake.AvatarFill = true

	shownAcross(t, r, true)

	if r.scr.covers() {
		t.Error("the avatar in a panel would spill over the interface")
	}
}

func TestTurningFillOffFitsTheAvatarAtItsNextPlacing(t *testing.T) {
	r := newRig(t, always())
	r.m.wake.AvatarFill = true
	shownAcross(t, r, false)

	r.a.fill.OnCommand(false)
	r.a.Place(0, display.Rect{W: 1280, H: 800}, false)

	if r.scr.covers() {
		t.Error("the avatar is still cropped after fill was turned off")
	}
}

func TestTheFillSettingIsOffByDefault(t *testing.T) {
	if schema.DefaultWake().AvatarFill {
		t.Error("fill is on by default")
	}
}
