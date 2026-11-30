package homeassistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/ygelfand/libcountertop/pkg/assistant/timer"
)

const (
	timerList   = "echolocal.timers"
	timerStart  = "echolocal.timer_start"
	timerPause  = "echolocal.timer_pause"
	timerResume = "echolocal.timer_resume"
	timerCancel = "echolocal.timer_cancel"
)

func (h *Controller) ListTimers(ctx context.Context, node string) ([]timer.Listed, error) {
	raw, err := h.Ask(ctx, timerList, map[string]string{"node": node}, nil, pingReply)
	if err != nil {
		return nil, err
	}
	var answer struct {
		Timers []struct {
			ID     string `json:"timer_id"`
			Name   string `json:"name"`
			Total  int    `json:"total"`
			Left   int    `json:"left"`
			Paused bool   `json:"paused"`
		} `json:"timers"`
	}
	if err := json.Unmarshal(raw, &answer); err != nil {
		return nil, fmt.Errorf("homeassistant: the %s answer: %w", timerList, err)
	}
	out := make([]timer.Listed, len(answer.Timers))
	for i, t := range answer.Timers {
		out[i] = timer.Listed{
			ID:     t.ID,
			Name:   t.Name,
			Total:  time.Duration(t.Total) * time.Second,
			Left:   time.Duration(t.Left) * time.Second,
			Paused: t.Paused,
		}
	}
	return out, nil
}

func (h *Controller) StartTimer(
	ctx context.Context,
	node, name string,
	d time.Duration,
) (string, error) {
	data := map[string]string{
		"node":     node,
		"duration": strconv.FormatInt(int64(max(d, time.Second)/time.Second), 10),
	}
	if name != "" {
		data["name"] = name
	}
	raw, err := h.Ask(ctx, timerStart, data, nil, pingReply)
	if err != nil {
		return "", err
	}
	var started struct {
		TimerID string `json:"timer_id"`
	}
	if err := json.Unmarshal(raw, &started); err != nil {
		return "", fmt.Errorf("homeassistant: the %s answer: %w", timerStart, err)
	}
	if started.TimerID == "" {
		return "", errors.New("homeassistant: " + timerStart + " returned no timer_id")
	}
	return started.TimerID, nil
}

func (h *Controller) PauseTimer(ctx context.Context, id string) error {
	return h.Call(ctx, timerPause, map[string]string{"timer_id": id})
}

func (h *Controller) ResumeTimer(ctx context.Context, id string) error {
	return h.Call(ctx, timerResume, map[string]string{"timer_id": id})
}

func (h *Controller) CancelTimer(ctx context.Context, id string) error {
	return h.Call(ctx, timerCancel, map[string]string{"timer_id": id})
}
