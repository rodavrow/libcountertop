package ccs

import (
	"bytes"
	"testing"

	"google.golang.org/protobuf/encoding/protowire"
)

func volumeOnly() map[string]map[string]traitState {
	return map[string]map[string]traitState{
		"cast_receiver": {
			"volume": func() map[string]any { return map[string]any{"level": 0.5, "muted": false} },
		},
	}
}

func TestAnEmptyRequestReportsEverythingKnown(t *testing.T) {
	got, err := statusJSON(volumeOnly(), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"components":[{"component":"cast_receiver","traits":[{"level":0.5,"muted":false,"trait":"volume"}]}]}`
	if string(got) != want {
		t.Errorf("got %s", got)
	}
}

func TestUnknownComponentsAndTraitsAreLeftOut(t *testing.T) {
	got, err := statusJSON(volumeOnly(), []request{
		{Component: "cast_receiver", Traits: []string{"media", "volume"}},
		{Component: "display"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"components":[{"component":"cast_receiver","traits":[{"level":0.5,"muted":false,"trait":"volume"}]}]}`
	if string(got) != want {
		t.Errorf("got %s", got)
	}
}

func TestTheReportEchoesTheRequestContext(t *testing.T) {
	echo := []byte{0x0a, 0x02, 'i', 'd'}
	body := statusBody([]byte(`{}`), echo)
	msg, err := field(body, 1)
	if err != nil {
		t.Fatal(err)
	}
	status, err := field(msg, 1)
	if err != nil || string(status) != "{}" {
		t.Errorf("status %q, %v", status, err)
	}
	got, err := field(msg, 2)
	if err != nil || !bytes.Equal(got, echo) {
		t.Errorf("context %x, %v", got, err)
	}
	if _, _, n := protowire.ConsumeTag(body); n != 1 {
		t.Errorf("outer tag length %d", n)
	}
}
