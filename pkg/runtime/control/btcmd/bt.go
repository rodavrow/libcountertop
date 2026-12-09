package btcmd

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/ygelfand/libcountertop/pkg/bluetooth/a2dp"
	"github.com/ygelfand/libcountertop/pkg/bluetooth/avrcp"
	"github.com/ygelfand/libcountertop/pkg/bluetooth/hci"
	"github.com/ygelfand/libcountertop/pkg/runtime/control"
)

type Sink interface {
	Looking()
	Look(class uint16)
	Hello()
	Thumbnail(handle string)
	Art(psm uint16)
	Browsing()
	Queue()
	Dump(within time.Duration) (string, error)
	Attributes(ids ...uint32)
	Inquire(ctx context.Context, within time.Duration) ([]hci.Found, error)
	Connect(address string) error
	Disconnect(address string) error
	Forget(address string) error
	SetInRoom(address string, on bool) error
	SetOffset(address string, ms int) error
	Outputs() []a2dp.Output
	Incoming() []a2dp.Incoming
	Radio() (hci.RadioState, error)
}

func Command(sink Sink, logTag string) *cobra.Command {
	return control.BluetoothCommand(Run(sink, logTag))
}

func Run(sink Sink, logTag string) func([]string) (string, error) {
	logcat := "adb logcat -s " + logTag
	return func(args []string) (string, error) {
		if len(args) == 0 {
			return "", fmt.Errorf("bt: %q is not one of its commands", "")
		}

		switch args[0] {
		case "trace":
			within := 30 * time.Second
			if len(args) > 1 {
				ms, err := strconv.Atoi(args[1])
				if err != nil || ms < 0 {
					return "", fmt.Errorf("bt: %q is not a number of milliseconds", args[1])
				}
				within = time.Duration(ms) * time.Millisecond
			}

			a2dp.Trace(within)
			return fmt.Sprintf("tracing frames for %s, then: %s\n", within, logcat), nil

		case "look":
			a2dp.Trace(10 * time.Second)

			if len(args) < 2 {
				sink.Looking()
				return "asked for a lookup channel, then: bt look 110c\n", nil
			}

			class, err := strconv.ParseUint(strings.TrimPrefix(args[1], "0x"), 16, 16)
			if err != nil {
				return "", fmt.Errorf("bt: %q is not a service class", args[1])
			}

			sink.Look(uint16(class))
			return fmt.Sprintf("looking up %#04x, watch the trace\n", class), nil

		case "art":
			a2dp.Trace(10 * time.Second)

			if len(args) < 2 {
				return "", fmt.Errorf("bt: art PSM | art hello | art HANDLE")
			}

			switch {
			case args[1] == "hello":
				sink.Hello()
				return "connecting to the image service, then: bt art HANDLE\n", nil

			// A BIP image handle is seven digits and a channel is hex.
			case len(args[1]) == 7 && isDigits(args[1]):
				sink.Thumbnail(args[1])
				return fmt.Sprintf("asked for image %s, watch the trace\n", args[1]), nil
			}

			psm, err := strconv.ParseUint(strings.TrimPrefix(args[1], "0x"), 16, 16)
			if err != nil {
				return "", fmt.Errorf(
					"bt: %q is neither a channel nor a seven digit handle",
					args[1],
				)
			}

			sink.Art(uint16(psm))
			return fmt.Sprintf(
				"asked for the image channel on %#04x, then: bt art hello\n",
				psm,
			), nil

		case "browse":
			a2dp.Trace(10 * time.Second)
			sink.Browsing()
			return "asked for the browsing channel, then: " + logcat + "\n", nil

		case "queue":
			a2dp.Trace(10 * time.Second)
			sink.Queue()
			return "asked the addressed player what is lined up, then: " + logcat + "\n", nil

		case "dump":
			within := 5 * time.Second
			if len(args) > 1 {
				secs, err := strconv.Atoi(args[1])
				if err != nil || secs <= 0 {
					return "", fmt.Errorf("bt: %q is not a number of seconds", args[1])
				}
				within = time.Duration(secs) * time.Second
			}
			return sink.Dump(within)

		case "attrs":
			ids := []uint32{avrcp.AttrCoverArt}
			if len(args) > 1 {
				ids = nil
				for _, a := range args[1:] {
					n, err := strconv.ParseUint(a, 0, 32)
					if err != nil {
						return "", fmt.Errorf("bt: %q is not an attribute id", a)
					}
					ids = append(ids, uint32(n))
				}
			}

			a2dp.Trace(3 * time.Second)
			sink.Attributes(ids...)
			return fmt.Sprintf("asked for %v, watch the trace\n", ids), nil

		case "out":
			return out(sink, logcat, args[1:])

		case "radio":
			return radio(sink)
		}
		return "", fmt.Errorf("bt: %q is not one of its commands", args[0])
	}
}

const scanLongest = 60

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

func radio(sink Sink) (string, error) {
	st, err := sink.Radio()
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "address   %s  %q  class %02x%02x%02x\n", st.Address, st.Name,
		st.Class[2], st.Class[1], st.Class[0])
	fmt.Fprintf(&b, "page      scan %-3s  every %v for %v  interlaced %v  timeout %v\n",
		onOff(st.PageScan), st.PageInterval, st.PageWindow, st.PageInterlaced, st.PageTimeout)
	fmt.Fprintf(&b, "inquiry   scan %-3s  every %v for %v  interlaced %v\n",
		onOff(st.InquiryScan), st.InquiryInterval, st.InquiryWindow, st.InquiryInterlaced)
	fmt.Fprintf(&b, "accept    timeout %v  link policy %#04x\n", st.AcceptTimeout, st.LinkPolicy)
	fmt.Fprintf(&b, "buffers   %d of %d free, %d bytes", st.Free, st.Buffers, st.Packet)
	if st.Shared {
		b.WriteString("  (BLE shares them)\n")
	} else {
		fmt.Fprintf(&b, "  BLE %d of %d free, %d bytes\n", st.LEFree, st.LEBuffers, st.LEPacket)
	}
	for _, l := range st.Links {
		kind, role := "classic", "peripheral"
		if l.LE {
			kind = "ble"
		}
		if l.Central {
			role = "central"
		}
		fmt.Fprintf(&b, "link %#04x %-7s %-10s held %d of %d  queued %d  rssi %d dBm",
			l.Handle, kind, role, l.Held, l.Share, l.Queued, l.RSSI)
		if l.Supervision > 0 {
			fmt.Fprintf(&b, "  supervision %v", l.Supervision)
		}
		b.WriteString("\n")
	}
	for _, in := range sink.Incoming() {
		fmt.Fprintf(&b, "source %#04x %s  selected %v  playing %v  %s\n",
			in.Handle, in.Address, in.Selected, in.Playing, in.Name)
	}
	for _, o := range sink.Outputs() {
		if !o.Linked {
			continue
		}
		fmt.Fprintf(&b, "speaker %#04x %s  %-10s absolute %v  delay %v  %s\n",
			o.Handle, o.Address, o.Stage, o.Absolute, o.Delay, o.Name)
	}
	for _, p := range st.Problems {
		fmt.Fprintf(&b, "unread    %s\n", p)
	}
	return b.String(), nil
}

func out(sink Sink, logcat string, args []string) (string, error) {
	if len(args) == 0 {
		var b strings.Builder
		for _, o := range sink.Outputs() {
			auto := "manual"
			if o.Autoconnect {
				auto = "autoconnect"
			}
			room := "elsewhere"
			if o.InRoom {
				room = "in room"
			}
			fmt.Fprintf(&b, "%s  %-12s %-11s %-9s %3d dB  %4d ms %+4d ms  %s\n", o.Address, o.Stage,
				auto, room, o.Trim, o.Delay.Milliseconds(), o.Offset, o.Name)
		}
		if b.Len() == 0 {
			return "no speakers\n", nil
		}
		return b.String(), nil
	}

	switch args[0] {
	case "scan":
		secs := 10
		if len(args) > 1 {
			n, err := strconv.Atoi(args[1])
			if err != nil || n <= 0 || n > scanLongest {
				return "", fmt.Errorf("bt: %q is not 1 to %d seconds", args[1], scanLongest)
			}
			secs = n
		}
		found, err := sink.Inquire(context.Background(), time.Duration(secs)*time.Second)
		var b strings.Builder
		for _, f := range found {
			kind := "other"
			if f.Audio() {
				kind = "audio"
			}
			fmt.Fprintf(&b, "%s  %4d dBm  %-5s  %s\n", f.Address, f.RSSI, kind, f.Name)
		}
		if len(found) == 0 && err == nil {
			b.WriteString("nothing answered\n")
		}
		return b.String(), err

	case "connect":
		if len(args) < 2 {
			return "", fmt.Errorf("bt: out connect ADDRESS")
		}
		if err := sink.Connect(args[1]); err != nil {
			return "", err
		}
		return fmt.Sprintf("connecting to %s, then: %s\n", args[1], logcat), nil

	case "disconnect":
		if len(args) < 2 {
			return "", fmt.Errorf("bt: out disconnect ADDRESS")
		}
		if err := sink.Disconnect(args[1]); err != nil {
			return "", err
		}
		return fmt.Sprintf("disconnected %s\n", args[1]), nil

	case "forget":
		if len(args) < 2 {
			return "", fmt.Errorf("bt: out forget ADDRESS")
		}
		if err := sink.Forget(args[1]); err != nil {
			return "", err
		}
		return fmt.Sprintf("forgot %s\n", args[1]), nil

	case "offset":
		if len(args) < 3 {
			return "", fmt.Errorf("bt: out offset ADDRESS MS")
		}
		ms, err := strconv.Atoi(args[2])
		if err != nil {
			return "", fmt.Errorf("bt: %q is not a number of milliseconds", args[2])
		}
		if err := sink.SetOffset(args[1], ms); err != nil {
			return "", err
		}
		return fmt.Sprintf("%s delay adjusted by %+d ms\n", args[1], ms), nil

	case "room":
		if len(args) < 3 || args[2] != "on" && args[2] != "off" {
			return "", fmt.Errorf("bt: out room ADDRESS on|off")
		}
		if err := sink.SetInRoom(args[1], args[2] == "on"); err != nil {
			return "", err
		}
		return fmt.Sprintf("%s in this room: %s\n", args[1], args[2]), nil
	}
	return "", fmt.Errorf("bt: %q is not one of the out commands", args[0])
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}
