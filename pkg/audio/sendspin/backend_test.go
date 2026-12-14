package sendspin

import "testing"

func TestOnlyOneServerCanHoldTheRoom(t *testing.T) {
	l := NewListener(nil, nil, func() Identity { return Identity{} }, Callbacks{})
	if !l.take() || l.take() {
		t.Fatal("concurrent server admitted")
	}
	l.give()
	if !l.take() {
		t.Fatal("room not released")
	}
}
