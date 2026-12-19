package video

import (
	"bytes"
	"fmt"

	"github.com/bluenviron/mediacommon/v2/pkg/codecs/h264"
	"github.com/bluenviron/mediacommon/v2/pkg/codecs/h265"

	"github.com/ygelfand/libcountertop/pkg/display/surface"
)

var h264Profiles = map[uint8]string{
	66:  "Baseline",
	77:  "Main",
	88:  "Extended",
	100: "High",
	110: "High 10",
	122: "High 4:2:2",
	244: "High 4:4:4",
}

var hevcProfiles = map[uint8]string{
	1: "Main",
	2: "Main 10",
	3: "Main Still Picture",
	4: "Range Extensions",
}

func describe(codec uint32, data []byte) string {
	switch codec {
	case surface.AVC:
		for _, n := range units(data) {
			if len(n) > 0 && h264.NALUType(n[0]&0x1f) == h264.NALUTypeSPS {
				return describeH264(n)
			}
		}
	case surface.HEVC:
		for _, n := range units(data) {
			if len(n) > 1 && h265.NALUType((n[0]>>1)&0x3f) == h265.NALUType_SPS_NUT {
				return describeHEVC(n)
			}
		}
	case surface.VP9:
		return "VP9"
	case surface.MPEG4:
		return "MPEG-4 Part 2"
	}
	return ""
}

func describeH264(n []byte) string {
	var s h264.SPS
	if err := s.Unmarshal(n); err != nil {
		return "H.264"
	}
	name, ok := h264Profiles[s.ProfileIdc]
	if !ok {
		name = fmt.Sprintf("profile %d", s.ProfileIdc)
	}
	out := fmt.Sprintf("H.264 %s level %d.%d", name, s.LevelIdc/10, s.LevelIdc%10)
	if !s.FrameMbsOnlyFlag {
		out += " interlaced"
	}
	if fps := s.FPS(); fps > 0 {
		out += fmt.Sprintf(" %.0f fps", fps)
	}
	return out
}

func describeHEVC(n []byte) string {
	var s h265.SPS
	if err := s.Unmarshal(n); err != nil {
		return "HEVC"
	}
	p := s.ProfileTierLevel
	name, ok := hevcProfiles[p.GeneralProfileIdc]
	if !ok {
		name = fmt.Sprintf("profile %d", p.GeneralProfileIdc)
	}
	level := int(p.GeneralLevelIdc)
	out := fmt.Sprintf(
		"HEVC %s level %d.%d %d-bit",
		name,
		level/30,
		level%30/3,
		int(s.BitDepthLumaMinus8)+8,
	)
	if fps := s.FPS(); fps > 0 {
		out += fmt.Sprintf(" %.0f fps", fps)
	}
	return out
}

func mpeg4Header(codec uint32, data []byte) (head, rest []byte) {
	if codec != surface.MPEG4 {
		return nil, data
	}
	at := bytes.Index(data, []byte{0, 0, 1, 0xb6})
	if at <= 0 {
		return nil, data
	}
	return data[:at], data[at:]
}

func units(data []byte) [][]byte {
	var out [][]byte
	start := -1
	for i := 0; i+2 < len(data); i++ {
		if data[i] != 0 || data[i+1] != 0 || data[i+2] != 1 {
			continue
		}
		if start >= 0 {
			end := i
			if end > start && data[end-1] == 0 {
				end--
			}
			out = append(out, data[start:end])
		}
		start = i + 3
		i += 2
	}
	if start >= 0 && start < len(data) {
		out = append(out, data[start:])
	}
	return out
}
