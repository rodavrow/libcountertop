package nativeapi

import (
	"testing"

	esphome "github.com/ygelfand/go-esphome-device"
)

func TestSilentActionsReportTheirStatus(t *testing.T) {
	silent := &esphome.Action{Name: "open_app"}
	answering := &esphome.Action{Name: "alarm_list", Answers: true}
	chosen := &esphome.Action{Name: "fire", Response: esphome.ResponseNone}

	reporting([]*esphome.Action{silent, answering, chosen})

	if silent.Response != esphome.ResponseStatus {
		t.Errorf("a silent action got %v, want status", silent.Response)
	}
	if answering.Response != esphome.ResponseFromAnswers {
		t.Errorf("an answering action got %v, want it left alone", answering.Response)
	}
	if chosen.Response != esphome.ResponseNone {
		t.Errorf("an action that chose none got %v", chosen.Response)
	}
}
