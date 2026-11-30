package timercmd

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/ygelfand/libcountertop/pkg/assistant/timer"
)

const startFor = 10 * time.Second

type Timers interface {
	Now() timer.Card
	Start(ctx context.Context, name string, d time.Duration) error
	Pause(id string)
	Resume(id string)
	Cancel(id string)
	Stop() bool
	Ring()
	RingSilently()
}

func Command(timers func() *timer.Timers) *cobra.Command {
	return command(func() Timers { return timers() })
}

func command(timers func() Timers) *cobra.Command {
	list := func(c *cobra.Command, _ []string) error {
		c.Print(List(timers().Now()))
		return nil
	}
	group := &cobra.Command{
		Use:   "timer",
		Short: "The timers this device holds, started and controlled through Home Assistant",
		Args:  cobra.NoArgs,
		RunE:  list,
	}
	control := func(use, short string, do func(Timers, string)) *cobra.Command {
		return &cobra.Command{
			Use:   use + " ID|NAME",
			Short: short,
			Args:  cobra.MinimumNArgs(1),
			RunE: func(c *cobra.Command, args []string) error {
				ts := timers()
				e, err := Find(ts.Now(), strings.Join(args, " "))
				if err != nil {
					return err
				}
				do(ts, e.ID)
				c.Printf("%s %s sent\n", use, e.ID)
				return nil
			},
		}
	}
	group.AddCommand(
		&cobra.Command{
			Use:   "list",
			Short: "Each timer: id, name, time left of total, paused, failed or finished",
			Args:  cobra.NoArgs,
			RunE:  list,
		},
		&cobra.Command{
			Use:   "start DURATION [NAME]",
			Short: "Start a timer through Home Assistant; DURATION is seconds or 90s, 5m, 1h30m",
			Args:  cobra.MinimumNArgs(1),
			RunE: func(c *cobra.Command, args []string) error {
				d, err := Duration(args[0])
				if err != nil {
					return err
				}
				ctx, cancel := context.WithTimeout(c.Context(), startFor)
				defer cancel()
				if err := timers().Start(ctx, strings.Join(args[1:], " "), d); err != nil {
					return err
				}
				c.Printf("started %s\n", d)
				return nil
			},
		},
		control("pause", "Pause a timer", func(ts Timers, id string) { ts.Pause(id) }),
		control("resume", "Resume a paused timer", func(ts Timers, id string) { ts.Resume(id) }),
		control("cancel", "Cancel a timer", func(ts Timers, id string) { ts.Cancel(id) }),
		&cobra.Command{
			Use:   "ring [silent]",
			Short: "Rehearse a finished timer: ring with the timer sound, or silently",
			Args:  cobra.MaximumNArgs(1),
			RunE: func(c *cobra.Command, args []string) error {
				switch strings.Join(args, " ") {
				case "":
					timers().Ring()
				case "silent":
					timers().RingSilently()
				default:
					return fmt.Errorf("ring or ring silent, not ring %q", args[0])
				}
				c.Println("ringing")
				return nil
			},
		},
		&cobra.Command{
			Use:   "stop",
			Short: "Stop a ringing timer",
			Args:  cobra.NoArgs,
			RunE: func(c *cobra.Command, _ []string) error {
				if !timers().Stop() {
					return fmt.Errorf("nothing is ringing")
				}
				c.Println("stopped")
				return nil
			},
		},
	)
	return group
}

func Duration(s string) (time.Duration, error) {
	if n, err := strconv.Atoi(s); err == nil {
		if n <= 0 {
			return 0, fmt.Errorf("a duration above zero, not %q", s)
		}
		return time.Duration(n) * time.Second, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d < time.Second {
		return 0, fmt.Errorf("seconds or a duration like 90s, 5m, 1h30m, not %q", s)
	}
	return d, nil
}

func Find(c timer.Card, asked string) (timer.Entry, error) {
	var named []timer.Entry
	for _, e := range c.All {
		if e.ID == asked {
			return e, nil
		}
		if strings.EqualFold(e.Name, asked) {
			named = append(named, e)
		}
	}
	switch len(named) {
	case 1:
		return named[0], nil
	case 0:
		return timer.Entry{}, fmt.Errorf("no timer %q", asked)
	}
	return timer.Entry{}, fmt.Errorf("%d timers are named %q; use the id", len(named), asked)
}

func List(c timer.Card) string {
	if len(c.All) == 0 {
		return fmt.Sprintf("no timers ringing %v\n", c.Ringing)
	}
	var b strings.Builder
	for _, e := range c.All {
		state := "running"
		switch {
		case e.Done:
			state = "finished"
		case e.Failed:
			state = "failed"
		case e.Paused:
			state = "paused"
		}
		fmt.Fprintf(&b, "%s %q %s of %s %s\n", e.ID, e.Name,
			timer.Remaining(e.Left), timer.Remaining(e.Of), state)
	}
	fmt.Fprintf(&b, "ringing %v\n", c.Ringing)
	return b.String()
}
