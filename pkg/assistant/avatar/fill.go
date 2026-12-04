package avatar

import (
	"log/slog"

	esphome "github.com/ygelfand/go-esphome-device"
)

// newFill makes the device's "Avatar fill screen" switch: an avatar shown across the screen is
// scaled to cover it, cropping what falls outside, where a screen of another shape than the
// picture would otherwise show strips beside it. It is saved, and off until turned on.
// Integrations find it by display name on the main device, so the name is an English literal
// that never changes or is translated.
func (a *Avatars) newFill() {
	a.fill = &esphome.Switch{Base: esphome.Base{
		ObjectID: "avatar_fill_screen",
		Name:     "Avatar fill screen",
		Icon:     "mdi:fit-to-screen",
		Category: esphome.CategoryConfig,
	}}
	a.fill.OnCommand = a.setFill
	a.fill.Set(false)
}

func (a *Avatars) setFill(on bool) {
	if err := a.o.Write(0).AvatarFill(on); err != nil {
		slog.Error("saving avatar fill screen failed", "err", err)
		return
	}
	a.fill.Set(on)
	slog.Info("avatar fill screen", "on", on)
}
