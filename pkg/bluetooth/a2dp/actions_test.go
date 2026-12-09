package a2dp

import (
	"testing"

	esphome "github.com/ygelfand/go-esphome-device"
)

func action(t *testing.T, s *Sink, name string) *esphome.Action {
	t.Helper()
	for _, a := range s.Actions() {
		if a.Name == name {
			return a
		}
	}
	t.Fatalf("no action %q", name)
	return nil
}

func call(t *testing.T, args map[string]any) esphome.Call {
	t.Helper()
	c, err := esphome.NewCall(args)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestHomeAssistantCanListAndAdjustSpeakers(t *testing.T) {
	r := newRig(t)
	r.host.speakers.remember(kitchenAt.String())
	address := kitchenAt.String()

	set := action(t, r.host, "bluetooth_speaker_set")
	for _, c := range []map[string]any{
		{"address": address, "setting": "level", "value": "-6"},
		{"address": address, "setting": "in_room", "value": "on"},
		{"address": address, "setting": "offset", "value": "40"},
		{"address": address, "setting": "autoconnect", "value": "off"},
	} {
		if _, err := set.Run(call(t, c)); err != nil {
			t.Fatalf("%v: %v", c, err)
		}
	}
	for _, c := range []map[string]any{
		{"address": address, "setting": "level", "value": "loud"},
		{"address": address, "setting": "in_room", "value": "maybe"},
		{"address": address, "setting": "colour", "value": "red"},
	} {
		if _, err := set.Run(call(t, c)); err == nil {
			t.Errorf("%v was accepted", c)
		}
	}

	answer, err := action(t, r.host, "bluetooth_speakers").Run(call(t, map[string]any{}))
	if err != nil {
		t.Fatal(err)
	}
	list := answer.(map[string]any)["speakers"].([]map[string]any)
	if len(list) != 1 {
		t.Fatalf("listed %v", list)
	}
	got := list[0]
	if got["address"] != address || got["level"] != -6 || got["in_room"] != true ||
		got["offset"] != 40 || got["autoconnect"] != false {
		t.Errorf("listed %v", got)
	}
}
