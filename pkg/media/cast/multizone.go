package cast

import (
	"encoding/json"
	"net/http"
)

const NSMultizone = "urn:x-cast:com.google.cast.multizone"

const (
	TypeJoinGroup       = "multizone/join_group"
	TypeLeaveGroup      = "multizone/leave_group"
	TypeDisbandGroup    = "multizone/disband_group"
	TypeMultizoneStatus = "MULTIZONE_STATUS"
)

type zoneDevice struct {
	Capabilities int        `json:"capabilities"`
	DeviceID     string     `json:"deviceId"`
	Name         string     `json:"name"`
	Volume       zoneVolume `json:"volume"`
}

type zoneVolume struct {
	Level float64 `json:"level"`
	Muted bool    `json:"muted"`
}

type zoneStatus struct {
	RequestID int    `json:"requestId"`
	Type      string `json:"type"`
	Status    struct {
		Devices        []zoneDevice `json:"devices"`
		IsMultichannel bool         `json:"isMultichannel"`
	} `json:"status"`
}

func (r *Receiver) zone(m Message) ([]Message, error) {
	h, err := Kind(m.Payload)
	if err != nil {
		return nil, err
	}
	if h.Type != TypeGetStatus || r.JoinGroup == nil || r.Identity == nil {
		if r.Unspoken != nil {
			r.Unspoken(m.Namespace, h.Type)
		}
		return nil, nil
	}
	d := r.Identity()
	s := zoneStatus{RequestID: h.RequestID, Type: TypeMultizoneStatus}
	s.Status.Devices = []zoneDevice{{
		Capabilities: d.Profile.Zone,
		DeviceID:     d.UDN(),
		Name:         r.Name,
		Volume:       zoneVolume{Level: *r.volume.Level, Muted: *r.volume.Muted},
	}}
	return []Message{reply(m, NSMultizone, payload(s))}, nil
}

type MultizoneGroup struct {
	UUID              string  `json:"uuid"`
	Name              string  `json:"name"`
	ElectedLeader     string  `json:"elected_leader"`
	Leader            string  `json:"leader"`
	ChannelSelection  string  `json:"channel_selection"`
	StereoBalance     float64 `json:"stereo_balance"`
	MultichannelGroup bool    `json:"multichannel_group"`
	VideoGroup        bool    `json:"video_group"`
	CreatedByCloud    bool    `json:"created_by_cloud"`
}

type joinGroup struct {
	UUID              string  `json:"uuid"`
	Name              string  `json:"name"`
	Leader            string  `json:"leader"`
	ChannelSelection  string  `json:"channel_selection"`
	StereoBalance     float64 `json:"stereo_balance"`
	MultichannelGroup bool    `json:"multichannel_group"`
}

func (r *Receiver) multizone(m Message, req setupRequest) ([]Message, error) {
	switch req.Type {
	case TypeJoinGroup:
		var ask joinGroup
		if json.Unmarshal(req.Data, &ask) != nil || ask.UUID == "" || ask.Name == "" {
			return setupAnswer(m, req, http.StatusBadRequest, nil)
		}
		if r.JoinGroup(MultizoneGroup{
			UUID:              ask.UUID,
			Name:              ask.Name,
			Leader:            ask.Leader,
			ChannelSelection:  ask.ChannelSelection,
			StereoBalance:     ask.StereoBalance,
			MultichannelGroup: ask.MultichannelGroup,
		}) != nil {
			return setupAnswer(m, req, http.StatusConflict, nil)
		}
	default:
		var ask struct {
			UUID string `json:"uuid"`
		}
		if json.Unmarshal(req.Data, &ask) != nil || ask.UUID == "" {
			return setupAnswer(m, req, http.StatusBadRequest, nil)
		}
		if r.LeaveGroup(ask.UUID) != nil {
			return setupAnswer(m, req, http.StatusConflict, nil)
		}
	}
	return setupAnswer(m, req, http.StatusOK, nil)
}
