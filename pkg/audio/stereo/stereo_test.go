package stereo

import (
	"math"
	"testing"
)

func near(t *testing.T, name string, got int16, want float64) {
	t.Helper()
	if math.Abs(float64(got)-want*math.MaxInt16) > 2 {
		t.Errorf("%s = %d, want %.0f", name, got, want*math.MaxInt16)
	}
}

func TestStereoPassesThrough(t *testing.T) {
	out := Fold([]float32{0.5, -0.25}, Wave(2))
	near(t, "left", out[0], 0.5)
	near(t, "right", out[1], -0.25)
}

func TestMonoGoesToBothSides(t *testing.T) {
	out := Fold([]float32{0.5}, Wave(1))
	near(t, "left", out[0], 0.5)
	near(t, "right", out[1], 0.5)
}

func TestFiveOneKeepsTheCenterAndDropsTheLFE(t *testing.T) {
	scale := 1 / (1 + 2*minus3dB)
	center := Fold([]float32{0, 0, 1, 0, 0, 0}, Wave(6))
	near(t, "center left", center[0], minus3dB*scale)
	near(t, "center right", center[1], minus3dB*scale)
	lfe := Fold([]float32{0, 0, 0, 1, 0, 0}, Wave(6))
	near(t, "lfe left", lfe[0], 0)
	surround := Fold([]float32{0, 0, 0, 0, 1, 0}, Wave(6))
	near(t, "surround left", surround[0], minus3dB*scale)
	near(t, "surround right", surround[1], 0)
}

func TestFullScaleFiveOneDoesNotClip(t *testing.T) {
	out := Fold([]float32{1, 1, 1, 1, 1, 1}, Wave(6))
	near(t, "left", out[0], 1)
	near(t, "right", out[1], 1)
}

func TestVorbisOrderPutsTheCenterSecond(t *testing.T) {
	scale := 1 / (1 + 2*minus3dB)
	out := Fold([]float32{0, 1, 0, 0, 0, 0}, Vorbis(6))
	near(t, "center left", out[0], minus3dB*scale)
	near(t, "center right", out[1], minus3dB*scale)
	right := Fold([]float32{0, 0, 1, 0, 0, 0}, Vorbis(6))
	near(t, "right only", right[0], 0)
	near(t, "right", right[1], scale)
}

func TestUnknownLayoutsKeepTheFirstPair(t *testing.T) {
	out := Fold([]float32{0.5, -0.5, 1, 1, 1, 1, 1, 1, 1, 1}, Wave(10))
	near(t, "left", out[0], 0.5)
	near(t, "right", out[1], -0.5)
}
