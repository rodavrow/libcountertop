package callvideo

import "testing"

func TestADecoderStartsOnAKeyframe(t *testing.T) {
	var k keying
	if k.feeds(false) {
		t.Error("a decoder that has had no keyframe was offered a later frame")
	}
	if !k.feeds(true) {
		t.Fatal("a keyframe was held back")
	}
	k.fed(true, true)
	if !k.feeds(false) || k.wants() {
		t.Error("the frames after a keyframe were held back")
	}
}

func TestADecoderThatTurnedAFrameAwayWaitsForTheNextKeyframe(t *testing.T) {
	var k keying
	k.fed(true, false)
	if k.feeds(false) || !k.wants() {
		t.Error("frames were offered after the keyframe that opened the decoder was turned away")
	}
	k.fed(true, true)
	k.fed(false, false)
	if k.feeds(false) || !k.wants() {
		t.Error("frames were offered after one in the middle was turned away")
	}
	k.fed(true, true)
	if !k.feeds(false) {
		t.Error("the next keyframe did not start the decoder again")
	}
}
