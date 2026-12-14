package webapi

import (
	"bytes"
	"encoding/binary"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/ygelfand/libcountertop/pkg/audio/alerts"
	"github.com/ygelfand/libcountertop/pkg/audio/mix"
	"github.com/ygelfand/libcountertop/pkg/audio/tone"
	setting "github.com/ygelfand/libcountertop/pkg/settings"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

// Sounds plays what a domain's sound settings pick, here or on the device.
type Sounds interface {
	SettingSound(name string) (tone.Sound, bool)
	PreviewSetting(name string)
}

// Tones is what the web page needs to play the alarm and alert tones, here or on the device.
type Tones interface {
	SoundOf(c schema.Chime) tone.Sound
	Preview(c schema.Chime)
}

// The web page hears notes at this rate; the device plays them at its own.
const soundRate = 24000

// leveled is a Sounds that plays louder or softer than feedback does.
type leveled interface{ PlayLevel() float64 }

func (a *API) sound(w http.ResponseWriter, r *http.Request) {
	snd, ok := a.settingSound(w, r)
	if !ok {
		return
	}
	level := tone.Level
	if l, ok := a.o.Sounds[chi.URLParam(r, "domain")].(leveled); ok {
		level = l.PlayLevel()
	}
	serveSound(w, snd, level)
}

func (a *API) tone(w http.ResponseWriter, r *http.Request) {
	if snd, ok := a.alertTone(w, r); ok {
		serveSound(w, snd, alerts.Level)
	}
}

func (a *API) playTone(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.alertTone(w, r); ok {
		a.o.Tones.Preview(schema.Chime(chi.URLParam(r, "value")))
		w.WriteHeader(http.StatusNoContent)
	}
}

func (a *API) alertTone(w http.ResponseWriter, r *http.Request) (tone.Sound, bool) {
	if a.o.Tones == nil {
		http.NotFound(w, r)
		return tone.Sound{}, false
	}
	snd := a.o.Tones.SoundOf(schema.Chime(chi.URLParam(r, "value")))
	if snd.Empty() {
		http.Error(w, "this tone plays no sound", http.StatusNotFound)
		return tone.Sound{}, false
	}
	return snd, true
}

// sounding marks the fields whose pick can be played.
func (a *API) sounding(domain string, fields []setting.Field) []setting.Field {
	p := a.o.Sounds[domain]
	if p == nil {
		return fields
	}
	for i, f := range fields {
		_, fields[i].Sound = p.SettingSound(f.Name)
	}
	return fields
}

// serveSound sends a sound as the device would play it, at the level it plays it.
func serveSound(w http.ResponseWriter, snd tone.Sound, level float64) {
	pcm, rate, channels := snd.Clip, snd.Rate, snd.Channels
	if len(pcm) == 0 || rate <= 0 || channels <= 0 {
		pcm, rate, channels = mix.Chime(soundRate, 1, level, snd.Notes...), soundRate, 1
	} else {
		pcm = mix.Scale(pcm, level)
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(wav(pcm, rate, channels))
}

func (a *API) playSound(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.settingSound(w, r); !ok {
		return
	}
	a.o.Sounds[chi.URLParam(r, "domain")].PreviewSetting(chi.URLParam(r, "name"))
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) settingSound(w http.ResponseWriter, r *http.Request) (tone.Sound, bool) {
	p := a.o.Sounds[chi.URLParam(r, "domain")]
	if p == nil {
		http.NotFound(w, r)
		return tone.Sound{}, false
	}
	snd, ok := p.SettingSound(chi.URLParam(r, "name"))
	switch {
	case !ok:
		http.NotFound(w, r)
		return tone.Sound{}, false
	case snd.Empty():
		http.Error(w, "this setting plays no sound", http.StatusNotFound)
		return tone.Sound{}, false
	}
	return snd, true
}

// wav wraps 16-bit samples in the smallest header browsers play.
func wav(pcm []int16, rate, channels int) []byte {
	data := len(pcm) * 2
	var b bytes.Buffer
	b.Grow(44 + data)
	put := func(v any) { _ = binary.Write(&b, binary.LittleEndian, v) }
	b.WriteString("RIFF")
	put(uint32(36 + data))
	b.WriteString("WAVEfmt ")
	put(uint32(16))
	put(uint16(1))
	put(uint16(channels))
	put(uint32(rate))
	put(uint32(rate * channels * 2))
	put(uint16(channels * 2))
	put(uint16(16))
	b.WriteString("data")
	put(uint32(data))
	put(pcm)
	return b.Bytes()
}
