// Package stereo folds multichannel sound into the two channels the speakers play.
package stereo

import "math"

type Speaker int

const (
	Unused Speaker = iota
	Mono
	Left
	Right
	Center
	LFE
	LeftSurround
	RightSurround
	BackCenter
	LeftSide
	RightSide
)

type Layout []Speaker

const minus3dB = math.Sqrt2 / 2

func Wave(channels int) Layout {
	switch channels {
	case 1:
		return Layout{Mono}
	case 3:
		return Layout{Left, Right, Center}
	case 4:
		return Layout{Left, Right, Center, BackCenter}
	case 5:
		return Layout{Left, Right, Center, LeftSurround, RightSurround}
	case 6:
		return Layout{Left, Right, Center, LFE, LeftSurround, RightSurround}
	case 7:
		return Layout{Left, Right, Center, LFE, LeftSurround, RightSurround, BackCenter}
	case 8:
		return Layout{Left, Right, Center, LFE, LeftSurround, RightSurround, LeftSide, RightSide}
	}
	return pair(channels)
}

func Vorbis(channels int) Layout {
	switch channels {
	case 1:
		return Layout{Mono}
	case 3:
		return Layout{Left, Center, Right}
	case 4:
		return Layout{Left, Right, LeftSurround, RightSurround}
	case 5:
		return Layout{Left, Center, Right, LeftSurround, RightSurround}
	case 6:
		return Layout{Left, Center, Right, LeftSurround, RightSurround, LFE}
	case 7:
		return Layout{Left, Center, Right, LeftSide, RightSide, BackCenter, LFE}
	case 8:
		return Layout{Left, Center, Right, LeftSide, RightSide, LeftSurround, RightSurround, LFE}
	}
	return pair(channels)
}

func pair(channels int) Layout {
	l := make(Layout, max(channels, 0))
	if channels >= 1 {
		l[0] = Left
	}
	if channels >= 2 {
		l[1] = Right
	}
	return l
}

func gains(s Speaker) (left, right float64) {
	switch s {
	case Mono, Center, BackCenter:
		return minus3dB, minus3dB
	case Left:
		return 1, 0
	case Right:
		return 0, 1
	case LeftSurround, LeftSide:
		return minus3dB, 0
	case RightSurround, RightSide:
		return 0, minus3dB
	}
	return 0, 0
}

func Fold(samples []float32, l Layout) []int16 {
	n := len(l)
	if n == 0 {
		return nil
	}
	gl, gr := make([]float32, n), make([]float32, n)
	var sumL, sumR float64
	for c, s := range l {
		a, b := gains(s)
		if s == Mono {
			a, b = 1, 1
		}
		gl[c], gr[c] = float32(a), float32(b)
		sumL += a
		sumR += b
	}
	if peak := math.Max(sumL, sumR); peak > 1 {
		for c := range gl {
			gl[c] /= float32(peak)
			gr[c] /= float32(peak)
		}
	}
	return Mix(samples, gl, gr)
}

func Mix(samples, left, right []float32) []int16 {
	n := len(left)
	if n == 0 || len(right) != n {
		return nil
	}
	frames := len(samples) / n
	out := make([]int16, 2*frames)
	for i := range frames {
		frame := samples[i*n : (i+1)*n]
		var l, r float32
		for c, v := range frame {
			l += left[c] * v
			r += right[c] * v
		}
		out[2*i], out[2*i+1] = clip(l), clip(r)
	}
	return out
}

func clip(v float32) int16 {
	return int16(math.Max(-1, math.Min(1, float64(v))) * math.MaxInt16)
}
