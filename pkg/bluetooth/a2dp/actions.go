package a2dp

import (
	"context"
	"fmt"
	"strconv"
	"time"

	esphome "github.com/ygelfand/go-esphome-device"
)

const (
	scanDefault = 10 * time.Second
	scanLongest = 20 * time.Second
)

var addressArg = esphome.Arg{
	Name:        "address",
	Type:        esphome.ArgString,
	Description: "The speaker's Bluetooth address.",
	Example:     "00:11:22:33:44:55",
}

func (s *Sink) Actions() []*esphome.Action {
	return []*esphome.Action{
		{
			Name:        "bluetooth_speakers",
			Description: "List the Bluetooth speakers and headphones this device remembers, with their state.",
			Answers:     true,
			Run: func(esphome.Call) (any, error) {
				return map[string]any{"speakers": s.speakerList()}, nil
			},
		},
		{
			Name:        "bluetooth_speaker_scan",
			Description: "Look for Bluetooth speakers and headphones nearby.",
			Answers:     true,
			Args: []esphome.Arg{{
				Name:        "seconds",
				Type:        esphome.ArgInt,
				Description: "How long to look; 0 looks for 10 seconds.",
				Example:     "10",
			}},
			Run: func(c esphome.Call) (any, error) {
				within := scanDefault
				if n := c.Int("seconds"); n > 0 {
					within = min(time.Duration(n)*time.Second, scanLongest)
				}
				found, err := s.Inquire(context.Background(), within)
				if err != nil {
					return nil, err
				}
				out := []map[string]any{}
				for _, f := range found {
					out = append(out, map[string]any{
						"address": f.Address.String(),
						"name":    f.Name,
						"rssi":    f.RSSI,
						"audio":   f.Audio(),
					})
				}
				return map[string]any{"found": out}, nil
			},
		},
		{
			Name:        "bluetooth_speaker_connect",
			Description: "Connect to a Bluetooth speaker or headphones, pairing first if needed.",
			Args:        []esphome.Arg{addressArg},
			Run: func(c esphome.Call) (any, error) {
				return nil, s.Connect(c.String("address"))
			},
		},
		{
			Name:        "bluetooth_speaker_disconnect",
			Description: "Disconnect a Bluetooth speaker or headphones and stop reconnecting to it.",
			Args:        []esphome.Arg{addressArg},
			Run: func(c esphome.Call) (any, error) {
				return nil, s.Disconnect(c.String("address"))
			},
		},
		{
			Name:        "bluetooth_speaker_forget",
			Description: "Forget a Bluetooth speaker or headphones, removing the pairing.",
			Args:        []esphome.Arg{addressArg},
			Run: func(c esphome.Call) (any, error) {
				return nil, s.Forget(c.String("address"))
			},
		},
		{
			Name:        "bluetooth_speaker_set",
			Description: "Change one setting of a remembered Bluetooth speaker or headphones.",
			Args: []esphome.Arg{
				addressArg,
				{
					Name:        "setting",
					Type:        esphome.ArgString,
					Description: "autoconnect, level (dB), in_room or offset (ms).",
					Example:     "level",
				},
				{
					Name:        "value",
					Type:        esphome.ArgString,
					Description: "on or off for autoconnect and in_room, a number for level and offset.",
					Example:     "-6",
				},
			},
			Run: func(c esphome.Call) (any, error) {
				return nil, s.setSpeaker(
					c.String("address"),
					c.String("setting"),
					c.String("value"),
				)
			},
		},
	}
}

func (s *Sink) speakerList() []map[string]any {
	out := []map[string]any{}
	for _, o := range s.Outputs() {
		out = append(out, map[string]any{
			"address": o.Address, "name": o.Name, "stage": o.Stage, "linked": o.Linked,
			"playing": o.Playing, "autoconnect": o.Autoconnect, "level": o.Trim,
			"in_room": o.InRoom, "offset": o.Offset, "delay": o.Delay.Milliseconds(),
			"absolute": o.Absolute,
		})
	}
	return out
}

func (s *Sink) setSpeaker(address, name, value string) error {
	switch name {
	case "autoconnect", "in_room":
		var on bool
		switch value {
		case "on", "true":
			on = true
		case "off", "false":
		default:
			return fmt.Errorf("bluetooth: %s takes on or off, not %q", name, value)
		}
		if name == "autoconnect" {
			return s.SetAutoconnect(address, on)
		}
		return s.SetInRoom(address, on)
	case "level", "offset":
		n, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("bluetooth: %s takes a number, not %q", name, value)
		}
		if name == "level" {
			return s.SetTrim(address, n)
		}
		return s.SetOffset(address, n)
	}
	return fmt.Errorf("bluetooth: %q is not a speaker setting", name)
}
