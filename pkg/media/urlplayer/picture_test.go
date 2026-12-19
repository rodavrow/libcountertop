package urlplayer

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/cast"
	"github.com/ygelfand/libcountertop/pkg/media/playback"
)

func TestAnMKVWithH264ShowsPicturesAndPlaysSound(t *testing.T) {
	body, err := os.ReadFile("testdata/clip.mkv")
	if err != nil {
		t.Fatal(err)
	}
	url := serve(t, "video/x-matroska", body, true)
	tr := New(
		Options{HTTP: http.DefaultClient, Screen: true},
	).track(cast.Media{ContentID: url}, nil, 0)
	defer tr.close()
	if err := tr.ensure(); err != nil {
		t.Fatal(err)
	}
	if !tr.Pictured() {
		t.Fatal("an H.264 MKV is not pictured")
	}
	pic, err := tr.Live(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if pic.Codec != playback.H264 || pic.Width != 64 || pic.Height != 64 {
		t.Fatalf("picture %08x %dx%d, want H264 64x64", pic.Codec, pic.Width, pic.Height)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	first, at, err := pic.Next(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(first, []byte{0, 0, 0, 1}) || first[4]&0x1f != 7 {
		t.Fatalf(
			"first frame at %v starts % x, want an Annex-B SPS",
			at,
			first[:min(8, len(first))],
		)
	}
	if got := readAll(t, tr); len(got) < outRate {
		t.Fatalf("decoded %d samples alongside the picture, want about a second", len(got))
	}
}

func TestAnMKVOnABoardWithoutAScreenIsSoundOnly(t *testing.T) {
	body, err := os.ReadFile("testdata/clip.mkv")
	if err != nil {
		t.Fatal(err)
	}
	tr := newTrack(serve(t, "video/x-matroska", body, true), 0, nil)
	defer tr.close()
	if got := readAll(t, tr); len(got) < outRate {
		t.Fatalf("decoded %d samples, want about a second", len(got))
	}
	if tr.Pictured() {
		t.Fatal("a board without a screen asked for pictures")
	}
}

func TestAnAVIWithH264ShowsPicturesAndPlaysSound(t *testing.T) {
	for _, file := range []string{"testdata/clip.avi", "testdata/clip-ac3.avi"} {
		body, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		tr := New(
			Options{HTTP: http.DefaultClient, Screen: true},
		).track(cast.Media{ContentID: serve(t, "video/x-msvideo", body, true)}, nil, 0)
		if err := tr.ensure(); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		pic, err := tr.Live(context.Background())
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		if pic.Codec != playback.H264 || pic.Width != 64 || pic.Height != 64 {
			t.Fatalf(
				"%s: picture %08x %dx%d, want H264 64x64",
				file,
				pic.Codec,
				pic.Width,
				pic.Height,
			)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		first, _, err := pic.Next(ctx)
		cancel()
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		if !bytes.Contains(first[:min(64, len(first))], []byte{0, 0, 1, 0x67}) {
			t.Fatalf(
				"%s: first frame starts % x, want an Annex-B SPS",
				file,
				first[:min(16, len(first))],
			)
		}
		if got := readAll(t, tr); len(got) < 3*outRate {
			t.Fatalf(
				"%s: decoded %d samples alongside the picture, want about two seconds of stereo",
				file,
				len(got),
			)
		}
		tr.close()
	}
}

func TestAnAVIStartsPartWay(t *testing.T) {
	body, err := os.ReadFile("testdata/clip.avi")
	if err != nil {
		t.Fatal(err)
	}
	tr := newTrack(serve(t, "video/x-msvideo", body, true), time.Second, nil)
	defer tr.close()
	got := readAll(t, tr)
	if second := 2 * outRate; len(got) < second*9/10 || len(got) > second*3/2 {
		t.Fatalf(
			"decoded %d samples from 1s into a 2s clip, want about one second of stereo",
			len(got),
		)
	}
}

func TestAnAVIWithMPEG4PartTwoShowsPicturesAndPlaysSound(t *testing.T) {
	body, err := os.ReadFile("testdata/clip-xvid.avi")
	if err != nil {
		t.Fatal(err)
	}
	tr := New(
		Options{HTTP: http.DefaultClient, Screen: true},
	).track(cast.Media{ContentID: serve(t, "video/x-msvideo", body, true)}, nil, 0)
	defer tr.close()
	if err := tr.ensure(); err != nil {
		t.Fatal(err)
	}
	pic, err := tr.Live(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if pic.Codec != playback.MPEG4 || pic.Width != 64 || pic.Height != 64 {
		t.Fatalf("picture %08x %dx%d, want MPEG-4 64x64", pic.Codec, pic.Width, pic.Height)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	first, _, err := pic.Next(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(first, []byte{0, 0, 1}) || !bytes.Contains(first, []byte{0, 0, 1, 0xb6}) {
		t.Fatalf(
			"first frame starts % x, want start codes and a picture",
			first[:min(16, len(first))],
		)
	}
	if got := readAll(t, tr); len(got) < outRate {
		t.Fatalf(
			"decoded %d samples alongside the picture, want about a second of stereo",
			len(got),
		)
	}
}

func TestAnMPEG4AVIStartedPartWayLeadsWithItsHeaders(t *testing.T) {
	body, err := os.ReadFile("testdata/clip-xvid.avi")
	if err != nil {
		t.Fatal(err)
	}
	tr := New(
		Options{HTTP: http.DefaultClient, Screen: true},
	).track(cast.Media{ContentID: serve(t, "video/x-msvideo", body, true)}, nil, time.Second)
	defer tr.close()
	if err := tr.ensure(); err != nil {
		t.Fatal(err)
	}
	pic, err := tr.Live(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	first, at, err := pic.Next(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if at <= 0 || at > time.Second || !bytes.HasPrefix(first, []byte{0, 0, 1, 0xb0}) {
		t.Fatalf(
			"first frame at %v starts % x, want the keyframe before 1s led by its headers",
			at,
			first[:min(8, len(first))],
		)
	}
}

func TestAnMPEG4KeyframeGetsItsHeadersOnce(t *testing.T) {
	headers := []byte{0, 0, 1, 0xb0, 0x01, 0, 0, 1, 0x20, 0x08}
	picture := []byte{0, 0, 1, 0xb6, 0x10, 0x60}
	c := nalConfig{codec: playback.MPEG4, params: [][]byte{headers}}
	for _, k := range []struct {
		name string
		data []byte
		key  bool
		want []byte
	}{
		{"a bare keyframe", picture, true, slices.Concat(headers, picture)},
		{"a keyframe with its own headers", slices.Concat(headers, picture), true, slices.Concat(headers, picture)},
		{"a frame between keyframes", picture, false, picture},
	} {
		got, err := c.frame(k.data, k.key)
		if err != nil || !bytes.Equal(got, k.want) {
			t.Errorf("%s: % x (%v), want % x", k.name, got, err, k.want)
		}
	}
}

func TestAnEmptyPageInsteadOfAVideoSaysWhatCameBack(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=UTF-8")
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	tr := New(
		Options{HTTP: http.DefaultClient, Screen: true},
	).track(cast.Media{ContentID: srv.URL + "/movie.mkv"}, nil, 0)
	defer tr.close()
	err := tr.ensure()
	if !errors.Is(err, errUnplayable) ||
		!strings.Contains(err.Error(), "text/html; charset=UTF-8, 0 bytes") {
		t.Fatalf("err %v, want it unplayable naming the page and its size", err)
	}
}

func TestAnAVIWithAnUnknownVideoIsUnplayableByName(t *testing.T) {
	body, err := os.ReadFile("testdata/clip-mjpeg.avi")
	if err != nil {
		t.Fatal(err)
	}
	tr := New(
		Options{HTTP: http.DefaultClient, Screen: true},
	).track(cast.Media{ContentID: serve(t, "video/x-msvideo", body, true)}, nil, 0)
	defer tr.close()
	err = tr.ensure()
	if !errors.Is(err, errUnplayable) || !strings.Contains(err.Error(), "AVI video MJPG") {
		t.Fatalf("err %v, want it unplayable naming the AVI video", err)
	}
}

func TestAnMP4WithItsIndexAtTheEndShowsPicturesAndPlaysSound(t *testing.T) {
	body, err := os.ReadFile("testdata/clip.mp4")
	if err != nil {
		t.Fatal(err)
	}
	url := serve(t, "video/mp4", body, true)
	tr := New(
		Options{HTTP: http.DefaultClient, Screen: true},
	).track(cast.Media{ContentID: url}, nil, 0)
	defer tr.close()
	if err := tr.ensure(); err != nil {
		t.Fatal(err)
	}
	pic, err := tr.Live(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if pic.Codec != playback.H264 || pic.Width != 64 || pic.Height != 64 {
		t.Fatalf("picture %08x %dx%d, want H264 64x64", pic.Codec, pic.Width, pic.Height)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	first, _, err := pic.Next(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(first, []byte{0, 0, 0, 1}) || first[4]&0x1f != 7 {
		t.Fatalf("first frame starts % x, want an Annex-B SPS", first[:min(8, len(first))])
	}
	if got := readAll(t, tr); len(got) < 3*outRate {
		t.Fatalf(
			"decoded %d samples alongside the picture, want about two seconds of stereo",
			len(got),
		)
	}
}

func TestAnMP4StartsPartWay(t *testing.T) {
	body, err := os.ReadFile("testdata/clip.mp4")
	if err != nil {
		t.Fatal(err)
	}
	tr := newTrack(serve(t, "video/mp4", body, true), time.Second, nil)
	defer tr.close()
	got := readAll(t, tr)
	if second := 2 * outRate; len(got) < second*9/10 || len(got) > second*3/2 {
		t.Fatalf(
			"decoded %d samples from 1s into a 2s clip, want about one second of stereo",
			len(got),
		)
	}
}

func TestMatroskaSoundInEveryCodecWeDecode(t *testing.T) {
	for _, name := range []string{"mp3", "flac", "vorbis"} {
		body, err := os.ReadFile("testdata/sound-" + name + ".mka")
		if err != nil {
			t.Fatal(err)
		}
		tr := newTrack(serve(t, "audio/x-matroska", body, true), 0, nil)
		got := readAll(t, tr)
		tr.close()
		if second := 2 * outRate; len(got) < second {
			t.Errorf(
				"%s in matroska decoded %d samples, want over a second of stereo",
				name,
				len(got),
			)
		}
	}
}

func TestHEVCShowsPicturesInMKVAndMP4(t *testing.T) {
	for file, kind := range map[string]string{
		"testdata/clip-hevc.mkv": "video/x-matroska",
		"testdata/clip-hevc.mp4": "video/mp4",
	} {
		body, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		tr := New(
			Options{HTTP: http.DefaultClient, Screen: true},
		).track(cast.Media{ContentID: serve(t, kind, body, true)}, nil, 0)
		if err := tr.ensure(); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		pic, err := tr.Live(context.Background())
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		if pic.Codec != playback.HEVC || pic.Width != 64 || pic.Height != 64 {
			t.Fatalf(
				"%s: picture %08x %dx%d, want HEVC 64x64",
				file,
				pic.Codec,
				pic.Width,
				pic.Height,
			)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		first, _, err := pic.Next(ctx)
		cancel()
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		if !bytes.HasPrefix(first, []byte{0, 0, 0, 1}) || (first[4]>>1)&0x3f != 32 {
			t.Fatalf(
				"%s: first frame starts % x, want an Annex-B VPS",
				file,
				first[:min(8, len(first))],
			)
		}
		if got := readAll(t, tr); len(got) < outRate {
			t.Fatalf(
				"%s: decoded %d samples alongside the picture, want about a second",
				file,
				len(got),
			)
		}
		tr.close()
	}
}

func TestTenBitHEVCGoesToTheDecoder(t *testing.T) {
	body, err := os.ReadFile("testdata/clip-hevc10.mkv")
	if err != nil {
		t.Fatal(err)
	}
	tr := New(
		Options{HTTP: http.DefaultClient, Screen: true},
	).track(cast.Media{ContentID: serve(t, "video/x-matroska", body, true)}, nil, 0)
	defer tr.close()
	if err := tr.ensure(); err != nil {
		t.Fatal(err)
	}
	if !tr.Pictured() {
		t.Fatal("a Main 10 HEVC track was not offered to the decoder")
	}
}

func TestHEVCConfigRejectsARecordCutShort(t *testing.T) {
	record := make([]byte, 23)
	record[0], record[1], record[22] = 1, 1, 1
	if _, err := parseHEVCConfig(record); err == nil {
		t.Error("parsed an hvcC record whose array runs past its end")
	}
}

func TestAVCConfigRejectsARecordCutShort(t *testing.T) {
	if _, err := parseAVCConfig([]byte{1, 0x42, 0, 0x1e, 0xff, 0xe1, 0, 9, 0x67}); err == nil {
		t.Fatal("parsed an avcC record whose SPS runs past its end")
	}
}
