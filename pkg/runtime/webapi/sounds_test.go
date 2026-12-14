package webapi

import (
	"encoding/binary"
	"net/http"
	"testing"

	"github.com/ygelfand/libcountertop/pkg/audio/tone"
	setting "github.com/ygelfand/libcountertop/pkg/settings"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type chimes struct {
	sounds map[string]tone.Sound
	played []string
}

func (c *chimes) SettingSound(name string) (tone.Sound, bool) {
	snd, ok := c.sounds[name]
	return snd, ok
}
func (c *chimes) PreviewSetting(name string) { c.played = append(c.played, name) }

func TestSoundsNeedTheSounds(t *testing.T) {
	a, settings := controlFixture(t)
	if w := controlRequest(
		a,
		http.MethodGet,
		"/sounds/feedback/chime",
		"",
		nil,
		settings.v.Password,
	); w.Code != http.StatusNotFound {
		t.Errorf("sounds without them = %d, want 404", w.Code)
	}
}

func TestASoundPlaysHereAsWAVAndOnTheDevice(t *testing.T) {
	a, settings := controlFixture(t)
	c := &chimes{sounds: map[string]tone.Sound{
		"chime":   {Notes: []tone.Note{{Freq: 880, Ms: 100}}},
		"failure": {Clip: []int16{1, 2, 3, 4}, Rate: 16000, Channels: 2},
		"mute":    {},
	}}
	a.o.Sounds = map[string]Sounds{"feedback": c}
	pass := settings.v.Password

	if w := controlRequest(
		a,
		http.MethodGet,
		"/sounds/feedback/chime",
		"",
		nil,
		"",
	); w.Code != http.StatusUnauthorized {
		t.Errorf("a sound signed out = %d, want 401", w.Code)
	}

	w := controlRequest(a, http.MethodGet, "/sounds/feedback/chime", "", nil, pass)
	body := w.Body.Bytes()
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "audio/wav" || len(body) < 44 {
		t.Fatalf("chime = %d %s, %d bytes", w.Code, w.Header().Get("Content-Type"), len(body))
	}
	if string(body[:4]) != "RIFF" || string(body[8:12]) != "WAVE" ||
		binary.LittleEndian.Uint32(body[24:]) != soundRate ||
		int(binary.LittleEndian.Uint32(body[40:])) != len(body)-44 ||
		len(body)-44 != soundRate/10*2 {
		t.Errorf("chime is not a 100 ms %d Hz WAV: %d bytes", soundRate, len(body))
	}

	w = controlRequest(a, http.MethodGet, "/sounds/feedback/failure", "", nil, pass)
	body = w.Body.Bytes()
	if w.Code != http.StatusOK || binary.LittleEndian.Uint16(body[22:]) != 2 ||
		binary.LittleEndian.Uint32(body[24:]) != 16000 || len(body) != 44+8 {
		t.Errorf("a clip keeps its rate and channels: %d, %d bytes", w.Code, len(body))
	}

	for name, want := range map[string]int{"mute": http.StatusNotFound, "nothing": http.StatusNotFound} {
		if w := controlRequest(
			a,
			http.MethodGet,
			"/sounds/feedback/"+name,
			"",
			nil,
			pass,
		); w.Code != want {
			t.Errorf("%s = %d, want %d", name, w.Code, want)
		}
		if w := controlRequest(
			a,
			http.MethodPost,
			"/sounds/feedback/"+name+"/play",
			"",
			nil,
			pass,
		); w.Code != want {
			t.Errorf("playing %s = %d, want %d", name, w.Code, want)
		}
	}
	if w := controlRequest(
		a,
		http.MethodPost,
		"/sounds/feedback/chime/play",
		"",
		nil,
		pass,
	); w.Code != http.StatusNoContent {
		t.Errorf("playing chime on the device = %d, want 204", w.Code)
	}
	if len(c.played) != 1 || c.played[0] != "chime" {
		t.Errorf("the device played %v, want just chime", c.played)
	}
}

type ringer struct {
	sounds   map[schema.Chime]tone.Sound
	previews []schema.Chime
}

func (r *ringer) SoundOf(c schema.Chime) tone.Sound { return r.sounds[c] }
func (r *ringer) Preview(c schema.Chime)            { r.previews = append(r.previews, c) }

func TestATonePlaysHereAndOnTheDevice(t *testing.T) {
	a, settings := controlFixture(t)
	pass := settings.v.Password
	if w := controlRequest(
		a,
		http.MethodGet,
		"/tones/timer",
		"",
		nil,
		pass,
	); w.Code != http.StatusNotFound {
		t.Errorf("tones without them = %d, want 404", w.Code)
	}
	r := &ringer{sounds: map[schema.Chime]tone.Sound{
		"timer":      {Notes: []tone.Note{{Freq: 660, Ms: 50}}},
		"custom:bed": {Clip: []int16{9, 9}, Rate: 8000, Channels: 1},
	}}
	a.o.Tones = r

	w := controlRequest(a, http.MethodGet, "/tones/timer", "", nil, pass)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "audio/wav" ||
		w.Body.Len() != 44+soundRate/20*2 {
		t.Errorf("timer = %d %s, %d bytes", w.Code, w.Header().Get("Content-Type"), w.Body.Len())
	}
	if w := controlRequest(
		a,
		http.MethodGet,
		"/tones/custom:bed",
		"",
		nil,
		pass,
	); w.Code != http.StatusOK ||
		w.Body.Len() != 44+4 {
		t.Errorf("a custom tone = %d, %d bytes", w.Code, w.Body.Len())
	}
	if w := controlRequest(
		a,
		http.MethodPost,
		"/tones/none/play",
		"",
		nil,
		pass,
	); w.Code != http.StatusNotFound {
		t.Errorf("playing a silent tone = %d, want 404", w.Code)
	}
	if w := controlRequest(
		a,
		http.MethodPost,
		"/tones/custom:bed/play",
		"",
		nil,
		pass,
	); w.Code != http.StatusNoContent {
		t.Errorf("playing a custom tone on the device = %d, want 204", w.Code)
	}
	if len(r.previews) != 1 || r.previews[0] != "custom:bed" {
		t.Errorf("the device previewed %v, want custom:bed", r.previews)
	}
}

func TestOnlySoundFieldsAreMarked(t *testing.T) {
	a, settings := controlFixture(t)
	c := &chimes{sounds: map[string]tone.Sound{"chime": {Notes: []tone.Note{{Freq: 440, Ms: 10}}}}}
	a.o.Sounds = map[string]Sounds{"feedback": c}
	fields := a.sounding("feedback", []setting.Field{{Name: "chime"}, {Name: "level"}})
	if !fields[0].Sound || fields[1].Sound {
		t.Errorf("marked %+v, want only chime", fields)
	}
	if other := a.sounding("speaker", []setting.Field{{Name: "chime"}}); other[0].Sound {
		t.Error("a domain with no sounds got a sound field")
	}
	if w := controlRequest(
		a,
		http.MethodGet,
		"/sounds/speaker/chime",
		"",
		nil,
		settings.v.Password,
	); w.Code != http.StatusNotFound {
		t.Errorf("a domain with no sounds = %d, want 404", w.Code)
	}
}
