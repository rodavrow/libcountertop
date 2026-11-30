package streamhub

import (
	"context"
	"encoding/json"
	"html"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Event struct {
	ID, Ref            string
	Title, Short, Long string
	Start, End         time.Time
}

func (e Event) Progress(now time.Time) float64 {
	length := e.End.Sub(e.Start)
	if length <= 0 {
		return 0
	}
	return min(max(float64(now.Sub(e.Start))/float64(length), 0), 1)
}

// loose reads a value OpenWebif sends as a number on some receivers and a string on others.
type loose string

func (l *loose) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) != nil {
		s = string(b)
	}
	*l = loose(strings.TrimSpace(s))
	return nil
}

func (l loose) seconds() int64 {
	n, _ := strconv.ParseFloat(string(l), 64)
	return int64(n)
}

type row struct {
	ID       loose  `json:"id"`
	Begin    loose  `json:"begin_timestamp"`
	Duration loose  `json:"duration_sec"`
	Title    string `json:"title"`
	Short    string `json:"shortdesc"`
	Long     string `json:"longdesc"`
	Ref      string `json:"sref"`
}

func (r row) event() (Event, bool) {
	begin, length := r.Begin.seconds(), r.Duration.seconds()
	title := strings.TrimSpace(html.UnescapeString(r.Title))
	if begin <= 0 || length <= 0 || title == "" {
		return Event{}, false
	}
	start := time.Unix(begin, 0)
	return Event{
		ID: string(r.ID), Ref: r.Ref, Title: title,
		Short: strings.TrimSpace(html.UnescapeString(r.Short)),
		Long:  strings.TrimSpace(html.UnescapeString(r.Long)),
		Start: start, End: start.Add(time.Duration(length) * time.Second),
	}, true
}

func (c *Client) events(ctx context.Context, path string, q url.Values) ([]Event, error) {
	var r struct {
		Events []row `json:"events"`
	}
	if err := c.call(ctx, http.MethodGet, path, q, nil, &r); err != nil {
		return nil, err
	}
	out := make([]Event, 0, len(r.Events))
	for _, row := range r.Events {
		if e, ok := row.event(); ok {
			out = append(out, e)
		}
	}
	return out, nil
}

// On keeps what is on now by channel. A bouquet can list a channel with its name after the
// reference, where the guide has the bare reference.
type On map[string]Event

func bare(ref string) string {
	parts := strings.SplitN(ref, ":", 11)
	if len(parts) < 11 {
		return ref
	}
	return strings.Join(parts[:10], ":") + ":"
}

func (o On) For(ref string) Event {
	if e, ok := o[ref]; ok {
		return e
	}
	return o[bare(ref)]
}

func (c *Client) Now(ctx context.Context, bouquet string) (On, error) {
	events, err := c.events(ctx, "/api/epgbouquet", url.Values{"bRef": {bouquet}})
	if err != nil {
		return nil, err
	}
	out := make(On, len(events))
	for _, e := range events {
		for _, ref := range []string{e.Ref, bare(e.Ref)} {
			if _, ok := out[ref]; !ok {
				out[ref] = e
			}
		}
	}
	return out, nil
}

func (c *Client) Schedule(ctx context.Context, ref string) ([]Event, error) {
	events, err := c.events(ctx, "/api/epg", url.Values{"sRef": {ref}})
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(events, func(a, b Event) int { return a.Start.Compare(b.Start) })
	return events, nil
}

func Around(events []Event, now time.Time) (on, next Event) {
	for _, e := range events {
		switch {
		case !e.End.After(now):
		case !e.Start.After(now):
			on = e
		default:
			return on, e
		}
	}
	return on, Event{}
}
