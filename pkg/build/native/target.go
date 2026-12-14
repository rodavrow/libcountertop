package native

import (
	"fmt"
	"slices"
)

var APIs = []int{25, 27, 28, 29}

type Target struct {
	Name string
	API  int
}

func Select(targets []Target, board string) (int, error) {
	api := 0
	for _, t := range targets {
		if board != "" && t.Name != board {
			continue
		}
		if t.API == 0 {
			if board != "" {
				return 0, fmt.Errorf("board %q has no native helpers", board)
			}
			continue
		}
		if !slices.Contains(APIs, t.API) {
			return 0, fmt.Errorf("board %q uses unsupported native API %d", t.Name, t.API)
		}
		if api != 0 && api != t.API {
			return 0, fmt.Errorf(
				"native targets mix API %d and %d; select a board or build separate payloads",
				api,
				t.API,
			)
		}
		api = t.API
	}
	if api == 0 {
		return 0, fmt.Errorf("no native helper target for board %q", board)
	}
	return api, nil
}
