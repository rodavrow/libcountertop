package cast

import (
	"errors"
	"strings"
	"testing"
)

func zoneReceiver() *Receiver {
	r := NewReceiver("Den")
	r.Identity = func() Device {
		return Device{ID: "0123456789abcdef0123456789abcdef", Name: "Den", Profile: SmartSpeaker}
	}
	r.JoinGroup = func(MultizoneGroup) error { return nil }
	r.LeaveGroup = func(string) error { return nil }
	return r
}

func TestMultizoneStatusListsThisDeviceAlone(t *testing.T) {
	out, err := zoneReceiver().Receive(from(SenderID, NSMultizone, `{"type":"GET_STATUS","requestId":7}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 || out[0].Namespace != NSMultizone || out[0].Destination != SenderID {
		t.Fatalf("answered %+v", out)
	}
	want := `{"requestId":7,"type":"MULTIZONE_STATUS","status":{"devices":[{"capabilities":196612,"deviceId":"01234567-89ab-cdef-0123-456789abcdef","name":"Den","volume":{"level":1,"muted":false}}],"isMultichannel":false}}`
	if out[0].Payload != want {
		t.Errorf("payload %s", out[0].Payload)
	}
}

func TestMultizoneStatusIsUnspokenWithoutGroups(t *testing.T) {
	r := zoneReceiver()
	r.JoinGroup = nil
	var unspoken string
	r.Unspoken = func(namespace, kind string) { unspoken = namespace + " " + kind }
	out, err := r.Receive(from(SenderID, NSMultizone, `{"type":"GET_STATUS","requestId":7}`))
	if err != nil || len(out) != 0 {
		t.Fatalf("answered %+v, %v", out, err)
	}
	if unspoken != NSMultizone+" GET_STATUS" {
		t.Errorf("unspoken %q", unspoken)
	}
}

func TestJoinGroupIsAnsweredOKWithNoData(t *testing.T) {
	r := NewReceiver("Kitchen")
	var joined MultizoneGroup
	r.JoinGroup = func(g MultizoneGroup) error {
		joined = g
		return nil
	}
	r.LeaveGroup = func(string) error { return nil }
	envelope, _ := answer(
		t,
		r,
		`{"type":"multizone/join_group","request_id":1069,"cast_local_authorization_token":"","data":{"uuid":"11111111-2222-3333-4444-555555555555","name":"group"}}`,
	)
	if envelope["response_code"] != float64(200) || envelope["type"] != TypeJoinGroup {
		t.Errorf("envelope %v", envelope)
	}
	if _, ok := envelope["data"]; ok {
		t.Errorf("data in %v", envelope)
	}
	if joined.UUID != "11111111-2222-3333-4444-555555555555" || joined.Name != "group" ||
		joined.ElectedLeader != "" {
		t.Errorf("joined %+v", joined)
	}
}

func TestJoinGroupWithoutANameIsABadRequest(t *testing.T) {
	r := NewReceiver("Kitchen")
	r.JoinGroup = func(MultizoneGroup) error {
		t.Error("joined without a name")
		return nil
	}
	envelope, _ := answer(t, r,
		`{"type":"multizone/join_group","request_id":1,"data":{"uuid":"11111111"}}`)
	if envelope["response_code"] != float64(400) {
		t.Errorf("envelope %v", envelope)
	}
}

func TestARefusedJoinIsAConflict(t *testing.T) {
	r := NewReceiver("Kitchen")
	r.JoinGroup = func(MultizoneGroup) error { return errors.New("full") }
	envelope, _ := answer(t, r,
		`{"type":"multizone/join_group","request_id":1,"data":{"uuid":"11111111","name":"g"}}`)
	if envelope["response_code"] != float64(409) {
		t.Errorf("envelope %v", envelope)
	}
}

func TestLeaveAndDisbandAreAnsweredOK(t *testing.T) {
	r := NewReceiver("Kitchen")
	var left []string
	r.LeaveGroup = func(uuid string) error {
		left = append(left, uuid)
		return nil
	}
	for _, kind := range []string{TypeLeaveGroup, TypeDisbandGroup} {
		envelope, _ := answer(t, r,
			`{"type":"`+kind+`","request_id":2,"data":{"uuid":"11111111"}}`)
		if envelope["response_code"] != float64(200) {
			t.Errorf("%s envelope %v", kind, envelope)
		}
	}
	if len(left) != 2 {
		t.Errorf("left %v", left)
	}
}

func TestTheZoneRecordNamesTheDeviceAndEachGroup(t *testing.T) {
	got := ZoneRecords("0123456789ABCDEF0123456789ABCDEF", []MultizoneGroup{
		{UUID: "11111111-2222-3333-4444-555555555555", Name: "group"},
	})
	want := []string{
		"id=0123456789ABCDEF0123456789ABCDEF",
		"11111111-2222-3333-4444-555555555555=8|group",
		"UDS",
		"CGS",
	}
	if strings.Join(got, ";") != strings.Join(want, ";") {
		t.Errorf("records %q", got)
	}
}

func TestAJoinedGroupIsListedLikeAStockMember(t *testing.T) {
	e := NewEureka(kitchen, "Panel", "0.0.1")
	e.Multizone.Groups = []MultizoneGroup{{UUID: "11111111", Name: "group"}}
	got := e.Answer([]string{"multizone"}, nil)
	mz, _ := got["multizone"].(map[string]any)
	list, _ := mz["groups"].([]any)
	if len(list) != 1 {
		t.Fatalf("groups %v", mz["groups"])
	}
	g, _ := list[0].(map[string]any)
	for _, k := range []string{
		"uuid", "name", "elected_leader", "leader", "channel_selection",
		"stereo_balance", "multichannel_group", "video_group", "created_by_cloud",
	} {
		if _, ok := g[k]; !ok {
			t.Errorf("no %s in %v", k, g)
		}
	}
	if _, ok := g["cast_port"]; ok {
		t.Errorf("cast_port in %v", g)
	}
	empty := NewEureka(kitchen, "Panel", "0.0.1").Answer([]string{"multizone"}, nil)
	if groups := empty["multizone"].(map[string]any)["groups"]; groups == nil {
		t.Error("no groups gave null")
	}
}
