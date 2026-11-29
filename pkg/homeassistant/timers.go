package homeassistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"
)

const (
	timerStart  = "echolocal.timer_start"
	timerPause  = "echolocal.timer_pause"
	timerResume = "echolocal.timer_resume"
	timerCancel = "echolocal.timer_cancel"
)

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
