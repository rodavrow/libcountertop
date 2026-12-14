package ccs

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"strings"

	"google.golang.org/protobuf/encoding/protowire"
)

type traitState func() map[string]any

type request struct {
	Component string   `json:"component"`
	Traits    []string `json:"traits"`
}

func (m *Manager) components() map[string]map[string]traitState {
	return map[string]map[string]traitState{
		"cast_receiver": {
			"volume": func() map[string]any {
				level, muted := m.cfg.Volume()
				return map[string]any{"level": level, "muted": muted}
			},
		},
	}
}

func statusJSON(have map[string]map[string]traitState, asked []request) ([]byte, error) {
	if len(asked) == 0 {
		for name := range have {
			asked = append(asked, request{Component: name})
		}
		slices.SortFunc(
			asked,
			func(a, b request) int { return strings.Compare(a.Component, b.Component) },
		)
	}
	components := []map[string]any{}
	for _, r := range asked {
		traits, ok := have[r.Component]
		if !ok {
			slog.Debug(
				"cloud presence: status asked for an unknown component",
				"component",
				r.Component,
			)
			continue
		}
		names := r.Traits
		if len(names) == 0 {
			for name := range traits {
				names = append(names, name)
			}
			slices.Sort(names)
		}
		states := []map[string]any{}
		for _, name := range names {
			state, ok := traits[name]
			if !ok {
				slog.Debug(
					"cloud presence: status asked for an unknown trait",
					"component",
					r.Component,
					"trait",
					name,
				)
				continue
			}
			s := state()
			s["trait"] = name
			states = append(states, s)
		}
		components = append(components, map[string]any{"component": r.Component, "traits": states})
	}
	return json.Marshal(map[string]any{"components": components})
}

func statusBody(status, echo []byte) []byte {
	var msg []byte
	msg = protowire.AppendTag(msg, 1, protowire.BytesType)
	msg = protowire.AppendBytes(msg, status)
	msg = protowire.AppendTag(msg, 2, protowire.BytesType)
	msg = protowire.AppendBytes(msg, echo)
	var req []byte
	req = protowire.AppendTag(req, 1, protowire.BytesType)
	return protowire.AppendBytes(req, msg)
}

func (m *Manager) answerStatus(ctx context.Context, data []byte) {
	echo, err := field(data, 2)
	if err != nil {
		slog.Warn("cloud presence: GET_STATUS without a context", "err", err)
		return
	}
	var asked []request
	if raw, err := field(data, 1); err == nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, &asked); err != nil {
			slog.Warn("cloud presence: GET_STATUS components unreadable", "err", err)
			return
		}
	}
	status, err := statusJSON(m.components(), asked)
	if err != nil {
		slog.Warn("cloud presence: status not built", "err", err)
		return
	}
	if _, err := m.post(ctx, statusURL, statusBody(status, echo)); err != nil {
		slog.Warn("cloud presence: status report failed", "err", err)
		return
	}
	slog.Info("cloud presence: answered status", "status", string(status))
}
