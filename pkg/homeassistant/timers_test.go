package homeassistant

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/ygelfand/go-esphome-device/api"
)

func TestStartTimerSendsTheDeviceAndReadsTheTimerID(t *testing.T) {
	inner, _ := json.Marshal(map[string]string{"timer_id": "01JTIMER"})
	outer, _ := json.Marshal(map[string]string{"response": string(inner)})
	var asked string
	sent := map[string]string{}
	h, f := connected(func(req *api.HomeassistantActionRequest) *api.HomeassistantActionResponse {
		asked = req.GetService()
		for _, kv := range req.GetData() {
			sent[kv.GetKey()] = kv.GetValue()
		}
		return &api.HomeassistantActionResponse{Success: true, ResponseData: outer}
	})
	h.links[f] = &link{access: Allowed, integration: IntegrationReady, protocol: Protocol}

	id, err := h.StartTimer(context.Background(), "kitchen", "Simmer", 90*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if asked != timerStart || id != "01JTIMER" {
		t.Errorf("called %s, got %q", asked, id)
	}
	if sent["node"] != "kitchen" || sent["duration"] != "90" || sent["name"] != "Simmer" {
		t.Errorf("sent %v", sent)
	}
}

func TestATimerKeyCallsItsAction(t *testing.T) {
	var asked, timer string
	h, f := connected(func(req *api.HomeassistantActionRequest) *api.HomeassistantActionResponse {
		asked = req.GetService()
		for _, kv := range req.GetData() {
			if kv.GetKey() == "timer_id" {
				timer = kv.GetValue()
			}
		}
		return &api.HomeassistantActionResponse{Success: true}
	})
	h.links[f] = &link{access: Allowed, integration: IntegrationReady, protocol: Protocol}

	if err := h.CancelTimer(context.Background(), "01JTIMER"); err != nil {
		t.Fatal(err)
	}
	if asked != timerCancel || timer != "01JTIMER" {
		t.Errorf("called %s for %q", asked, timer)
	}
}
