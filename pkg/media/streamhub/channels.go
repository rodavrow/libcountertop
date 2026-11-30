package streamhub

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// Flags in the second field of an Enigma2 service reference.
const (
	flagDirectory = 7
	flagMarker    = 64
	flagNumbered  = 256
	flagInvisible = 512

	satellite = "1:0:"
	noName    = "<n/a>"
)

type Bouquet struct {
	Ref, Name string
}

type Channel struct {
	Ref, Name string
	Number    int
	Heading   bool
}

type service struct {
	Ref  string `json:"servicereference"`
	Name string `json:"servicename"`
}

func (s service) flags() int {
	parts := strings.SplitN(s.Ref, ":", 3)
	if len(parts) < 2 {
		return 0
	}
	n, _ := strconv.Atoi(parts[1])
	return n
}

// numbered follows the receiver's own numbering: a numbered marker takes a channel number
// without showing, and a channel that isn't a satellite one keeps its number but is left out.
func numbered(rows []service) []Channel {
	var out []Channel
	number := 0
	for _, s := range rows {
		flags, name := s.flags(), strings.TrimSpace(s.Name)
		switch {
		case flags&flagMarker != 0 && flags&flagNumbered != 0:
			number++
		case flags&flagMarker != 0:
			if flags&flagInvisible == 0 && name != "" && !strings.EqualFold(name, noName) {
				out = append(out, Channel{Name: name, Heading: true})
			}
		case flags&flagDirectory != 0:
		default:
			number++
			if strings.HasPrefix(s.Ref, satellite) {
				out = append(out, Channel{Ref: s.Ref, Name: name, Number: number})
			}
		}
	}
	return out
}

func Tunable(cs []Channel) []Channel {
	var out []Channel
	for _, c := range cs {
		if !c.Heading {
			out = append(out, c)
		}
	}
	return out
}

func (c *Client) Bouquets(ctx context.Context) ([]Bouquet, error) {
	var r struct {
		Bouquets [][]string `json:"bouquets"`
	}
	if err := c.call(ctx, http.MethodGet, "/api/bouquets", nil, nil, &r); err != nil {
		return nil, err
	}
	out := make([]Bouquet, 0, len(r.Bouquets))
	for _, b := range r.Bouquets {
		if len(b) >= 2 {
			out = append(out, Bouquet{Ref: b[0], Name: strings.TrimSpace(b[1])})
		}
	}
	return out, nil
}

func (c *Client) Channels(ctx context.Context, bouquet string) ([]Channel, error) {
	var r struct {
		Services []service `json:"services"`
	}
	q := url.Values{"sRef": {bouquet}}
	if err := c.call(ctx, http.MethodGet, "/api/services", q, nil, &r); err != nil {
		return nil, err
	}
	return numbered(r.Services), nil
}
