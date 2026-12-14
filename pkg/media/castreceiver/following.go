package castreceiver

import (
	"context"
	"crypto/tls"

	"github.com/ygelfand/libcountertop/pkg/media/cast"
	"github.com/ygelfand/libcountertop/pkg/media/castgroups"
)

func (s *Server) groupCertificate(ctx context.Context) (tls.Certificate, error) {
	f, chain, err := s.forecast.get(ctx)
	if err != nil {
		return tls.Certificate{}, err
	}
	return f.Certificate(chain)
}

func (s *Server) following(device cast.Device) *castgroups.Groups {
	return castgroups.NewGroups(castgroups.Config{
		Identity: func() castgroups.Identity {
			return castgroups.Identity{
				Name:    s.config.Name(),
				UDN:     device.UDN(),
				CloudID: device.CloudID(),
				Volume:  float32(s.config.Volume.Level()) / 100,
				Muted:   s.config.Volume.Muted(),
			}
		},
		Certificate: s.groupCertificate,
		Output:      s.config.GroupOutput,
		Arbitration: s.config.GroupTurns,
		Media:       s.config.GroupMedia,
		Volume: func(level float32, muted bool) {
			s.loud.asked(float64(level), muted)
		},
	})
}

func withoutGroups(e *cast.Eureka) {
	e.DeviceInfo.Capabilities.CloudGroupsSupported = false
	e.DeviceInfo.Capabilities.MultizoneSupported = false
	e.DeviceInfo.Capabilities.SetGroupAudioDelaySupported = false
	e.Multizone.Groups = []cast.MultizoneGroup{}
}
