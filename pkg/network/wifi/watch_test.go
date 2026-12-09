package wifi

import (
	"errors"
	"net"
	"slices"
	"testing"
	"time"
)

type watched struct {
	w *watchdog

	now      time.Time
	up       bool
	gateway  net.IP
	answers  bool
	probeErr error

	rejoined  []time.Duration
	rejoinErr error
	avoided   []string
	forgiven  int
	began     time.Time
}

func watching() *watched {
	r := &watched{
		now:     time.Unix(1_800_000_000, 0),
		up:      true,
		gateway: net.IPv4(192, 168, 80, 1),
		answers: true,
	}
	r.began = r.now
	r.w = &watchdog{
		now:     func() time.Time { return r.now },
		up:      func() bool { return r.up },
		gateway: func() net.IP { return r.gateway },
		reach:   func(net.IP) (bool, error) { return r.answers, r.probeErr },
		rejoin: func() (string, error) {
			r.rejoined = append(r.rejoined, r.now.Sub(r.began))
			return "7a:45:58:49:8c:4a", r.rejoinErr
		},
		avoid:   func(bssid string) { r.avoided = append(r.avoided, bssid) },
		forgive: func() { r.forgiven++ },
	}
	r.w.check()
	return r
}

// runs checks the link every watchEvery for d.
func (r *watched) runs(d time.Duration) {
	for end := r.now.Add(d); r.now.Before(end); {
		r.now = r.now.Add(watchEvery)
		r.w.check()
	}
}

func TestAGatewayThatAnswersIsLeftAlone(t *testing.T) {
	r := watching()

	r.runs(24 * time.Hour)

	if len(r.rejoined) != 0 {
		t.Fatalf("rejoined at %v with a gateway that answers", r.rejoined)
	}
}

func TestAShortSilenceIsWaitedOut(t *testing.T) {
	r := watching()
	r.answers = false

	r.runs(deadAfter - watchEvery)
	r.answers = true
	r.runs(time.Hour)

	if len(r.rejoined) != 0 {
		t.Fatalf("rejoined at %v after a silence shorter than %v", r.rejoined, deadAfter)
	}
}

func TestASilentGatewayIsRejoinedWithGrowingRests(t *testing.T) {
	r := watching()
	r.answers = false

	r.runs(6 * time.Hour)

	first := deadAfter + watchEvery
	want := []time.Duration{
		first,
		first + 5*time.Minute,
		first + 15*time.Minute,
		first + 35*time.Minute,
		first + 75*time.Minute,
		first + 135*time.Minute,
		first + 195*time.Minute,
		first + 255*time.Minute,
		first + 315*time.Minute,
	}
	if !slices.Equal(r.rejoined, want) {
		t.Fatalf("rejoined at %v, want %v", r.rejoined, want)
	}
}

func TestASteadyAnswerEndsTheRests(t *testing.T) {
	r := watching()
	r.answers = false
	r.runs(time.Hour)
	r.answers = true
	r.runs(time.Hour)
	r.rejoined, r.began = nil, r.now

	r.answers = false
	r.runs(deadAfter + 2*watchEvery)

	if want := []time.Duration{deadAfter + watchEvery}; !slices.Equal(r.rejoined, want) {
		t.Fatalf("after recovering, rejoined at %v, want %v", r.rejoined, want)
	}
}

func TestABriefAnswerKeepsTheRest(t *testing.T) {
	r := watching()
	r.answers = false
	r.runs(deadAfter + watchEvery)
	r.answers = true
	r.runs(time.Minute)

	r.answers = false
	r.runs(time.Hour)

	first := deadAfter + watchEvery
	if len(r.rejoined) < 2 || r.rejoined[1] != first+firstRest {
		t.Fatalf("rejoined at %v, want the second no sooner than %v", r.rejoined, first+firstRest)
	}
}

func TestARejoinThatFailsStillRests(t *testing.T) {
	r := watching()
	r.answers, r.rejoinErr = false, errors.New("no supplicant")

	r.runs(deadAfter + firstRest)

	if len(r.rejoined) != 1 {
		t.Fatalf("tried at %v, want one try before the rest is over", r.rejoined)
	}
}

func TestALostAddressCountsAsSilence(t *testing.T) {
	r := watching()
	r.gateway = nil

	r.runs(deadAfter + watchEvery)

	if len(r.rejoined) != 1 {
		t.Fatalf("rejoined at %v, want once after the address and its route went", r.rejoined)
	}
}

func TestAnotherGatewayMustAnswerBeforeItsSilenceCounts(t *testing.T) {
	r := watching()
	r.gateway, r.answers = net.IPv4(10, 0, 0, 1), false

	r.runs(time.Hour)

	if len(r.rejoined) != 0 {
		t.Fatalf("rejoined at %v on a network whose gateway never answered", r.rejoined)
	}
}

func TestTheAccessPointLeftIsAvoidedAgainOnceBack(t *testing.T) {
	r := watching()
	r.answers = false
	r.runs(deadAfter + watchEvery)

	r.answers = true
	r.runs(10 * time.Minute)

	if want := []string{"7a:45:58:49:8c:4a"}; !slices.Equal(r.avoided, want) {
		t.Fatalf("avoided %v after rejoining, want %v once", r.avoided, want)
	}
}

func TestAGatewayThatNeverAnsweredIsNotGroundsToRejoin(t *testing.T) {
	r := watching()
	r.w.seen = false
	r.answers = false

	r.runs(24 * time.Hour)

	if len(r.rejoined) != 0 {
		t.Fatalf("rejoined at %v although asking has never worked here", r.rejoined)
	}
}

func TestNothingIsRejoinedWhileNotAssociated(t *testing.T) {
	r := watching()
	r.answers, r.up = false, false

	r.runs(time.Hour)
	r.up = true
	r.runs(deadAfter - watchEvery)

	if len(r.rejoined) != 0 {
		t.Fatalf("rejoined at %v; the silence counts from the association", r.rejoined)
	}
}

func TestNothingIsRejoinedBeforeAnAddress(t *testing.T) {
	r := watching()
	r.w.seen = false
	r.answers, r.gateway = false, nil

	r.runs(time.Hour)

	if len(r.rejoined) != 0 {
		t.Fatalf("rejoined at %v before the network ever gave an address", r.rejoined)
	}
}

func TestAProbeThatFailsIsNotSilence(t *testing.T) {
	r := watching()
	r.answers = false
	r.runs(deadAfter - watchEvery)

	r.probeErr = errors.New("no packet socket")
	r.runs(time.Hour)
	r.probeErr = nil
	r.runs(deadAfter - watchEvery)

	if len(r.rejoined) != 0 {
		t.Fatalf("rejoined at %v although the gateway could not be asked", r.rejoined)
	}
}

func TestTheAccessPointLeftIsForgivenLater(t *testing.T) {
	r := watching()
	r.answers = false
	r.runs(deadAfter + watchEvery)
	r.answers = true

	r.runs(avoidFor - watchEvery)
	early := r.forgiven
	r.runs(2 * watchEvery)

	if early != 0 || r.forgiven != 1 {
		t.Fatalf(
			"forgiven %d times before %v and %d after, want 0 and 1",
			early,
			avoidFor,
			r.forgiven,
		)
	}
}

func TestTheGatewayIsTheInterfacesDefaultRoute(t *testing.T) {
	const routes = "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n" +
		"eth0\t00000000\t0100A8C0\t0003\t0\t0\t0\t00000000\t0\t0\t0\n" +
		"wlan0\t0050A8C0\t00000000\t0001\t0\t0\t0\t00FFFFFF\t0\t0\t0\n" +
		"wlan0\t00000000\t0150A8C0\t0003\t0\t0\t0\t00000000\t0\t0\t0\n"

	if got := gatewayOf(routes, "wlan0"); !got.Equal(net.IPv4(192, 168, 80, 1)) {
		t.Errorf("gateway of wlan0 = %v, want 192.168.80.1", got)
	}
	onLink := "wlan0\t00000000\t0150A8C0\t0001\t0\t0\t0\t00000000\t0\t0\t0\n"
	if got := gatewayOf(onLink, "wlan0"); got != nil {
		t.Errorf("gateway of a route with no gateway flag = %v, want none", got)
	}
	if got := gatewayOf(routes, "wlan1"); got != nil {
		t.Errorf("gateway of wlan1 = %v, want none", got)
	}
	if got := gatewayOf("wlan0\t00000000\tzz\t0003\n", "wlan0"); got != nil {
		t.Errorf("gateway of a malformed route = %v, want none", got)
	}
}

type supplicant struct {
	replies map[string]string
	sent    []string
}

func (s *supplicant) Cmd(cmd string) (string, error) {
	s.sent = append(s.sent, cmd)
	if out, ok := s.replies[cmd]; ok {
		return out, nil
	}
	return "OK", nil
}

func TestLeavingAvoidsTheAccessPointAndReassociates(t *testing.T) {
	s := &supplicant{replies: map[string]string{
		"STATUS": "bssid=7a:45:58:49:8c:4a\nssid=home\nwpa_state=COMPLETED",
	}}

	left, err := leave(s)

	want := []string{"STATUS", "BLACKLIST 7a:45:58:49:8c:4a", "REASSOCIATE"}
	if err != nil || left != "7a:45:58:49:8c:4a" || !slices.Equal(s.sent, want) {
		t.Fatalf("left %q, err %v, sent %v, want %v", left, err, s.sent, want)
	}
}

func TestLeavingStillReassociatesWhenTheAccessPointCannotBeAvoided(t *testing.T) {
	s := &supplicant{replies: map[string]string{
		"STATUS":                      "bssid=7a:45:58:49:8c:4a\nwpa_state=COMPLETED",
		"BLACKLIST 7a:45:58:49:8c:4a": "UNKNOWN COMMAND",
	}}

	if _, err := leave(s); err != nil || s.sent[len(s.sent)-1] != "REASSOCIATE" {
		t.Fatalf("err %v, sent %v, want a reassociation", err, s.sent)
	}
}

func TestLeavingFailsWhenTheSupplicantRefuses(t *testing.T) {
	s := &supplicant{replies: map[string]string{"REASSOCIATE": "FAIL"}}

	if _, err := leave(s); err == nil {
		t.Fatal("a refused reassociation was reported as done")
	}
}
