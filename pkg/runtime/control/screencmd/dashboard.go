package screencmd

import (
	"encoding/json"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/ygelfand/libcountertop/pkg/homeassistant/lovelaceview"
)

func Dashboard(dashboards func() *lovelaceview.Feature) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "dashboard",
		Short: "Reach into the Home Assistant dashboard page",
	}
	var saver bool
	devtools := &cobra.Command{
		Use:   "devtools METHOD [PARAMS_JSON]",
		Short: "Send one DevTools method to the dashboard page and print the reply",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(c *cobra.Command, args []string) error {
			f := dashboards()
			view := f.Home
			if saver {
				view = f.Saver
			}
			var params json.RawMessage
			if len(args) == 2 {
				if !json.Valid([]byte(args[1])) {
					return fmt.Errorf("params are not JSON: %s", args[1])
				}
				params = json.RawMessage(args[1])
			}
			reply, err := view.DevTools(c.Context(), args[0], params)
			if err != nil {
				return err
			}
			c.Println(string(reply))
			return nil
		},
	}
	devtools.Flags().BoolVar(&saver, "saver", false, "the screensaver's dashboard page")
	cmd.AddCommand(devtools)
	return cmd
}
