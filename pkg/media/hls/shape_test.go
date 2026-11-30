package hls

import (
	"testing"

	"github.com/bluenviron/mediacommon/v2/pkg/codecs/h264"
)

func TestAPictureWithStretchedPixelsIsShownAtItsRealWidth(t *testing.T) {
	pal := func(v *h264.SPS_VUI) h264.SPS {
		return h264.SPS{
			PicWidthInMbsMinus1: 44, PicHeightInMapUnitsMinus1: 35, FrameMbsOnlyFlag: true, VUI: v,
		}
	}
	for name, c := range map[string]struct {
		vui  *h264.SPS_VUI
		w, h int
	}{
		"no shape given": {nil, 720, 576},
		"square pixels":  {&h264.SPS_VUI{AspectRatioInfoPresentFlag: true, AspectRatioIdc: 1}, 720, 576},
		"16:11 widescreen": {
			&h264.SPS_VUI{AspectRatioInfoPresentFlag: true, AspectRatioIdc: 4}, 1048, 576,
		},
		"64:45 spelled out": {
			&h264.SPS_VUI{
				AspectRatioInfoPresentFlag: true, AspectRatioIdc: 255, SarWidth: 64, SarHeight: 45,
			}, 1024, 576,
		},
		"a shape of nothing": {
			&h264.SPS_VUI{AspectRatioInfoPresentFlag: true, AspectRatioIdc: 255}, 720, 576,
		},
		"an unknown shape": {
			&h264.SPS_VUI{AspectRatioInfoPresentFlag: true, AspectRatioIdc: 99}, 720, 576,
		},
	} {
		if w, h := shown(pal(c.vui)); w != c.w || h != c.h {
			t.Errorf("%s: shown as %dx%d, want %dx%d", name, w, h, c.w, c.h)
		}
	}
}
