package castcmd

import (
	"context"
	"strings"
	"testing"

	"github.com/ygelfand/libcountertop/pkg/media/castgroups"
	"github.com/ygelfand/libcountertop/pkg/runtime/control"
)

type fakePage struct {
	tracing bool
	asked   string
}

func (f *fakePage) Describe() string { return "app Plex" }
func (f *fakePage) Eval(_ context.Context, expr string) (string, error) {
	f.asked = expr
	return "42", nil
}
func (f *fakePage) Trace(on bool) { f.tracing = on }
func (f *fakePage) Tracing() bool { return f.tracing }

type fakeGroups struct {
	on       bool
	swept    bool
	register int
}

func (f *fakeGroups) Multizone() bool { return f.on }
func (f *fakeGroups) Link() string    { return "linked" }
func (f *fakeGroups) Groups() []castgroups.GroupState {
	return []castgroups.GroupState{
		{UUID: "g1", Name: "Downstairs", Leader: "Kitchen speaker", Member: true, Following: true},
		{UUID: "g2", Name: "Upstairs"},
	}
}

func (f *fakeGroups) SweepGroups(context.Context) bool {
	f.swept = true
	return f.on
}
func (f *fakeGroups) Reregister() { f.register++ }

func run(t *testing.T, page func() Page, args ...string) (string, error) {
	t.Helper()
	return runWith(t, page, &fakeGroups{}, args...)
}

func runWith(t *testing.T, page func() Page, g Groups, args ...string) (string, error) {
	t.Helper()
	tree := control.NewTree()
	tree.Top(Command(page, func() Groups { return g }))
	return control.Execute(context.Background(), tree.Root, args)
}

func TestCastGroupsListsEveryGroupWithThisDevicesRole(t *testing.T) {
	g := &fakeGroups{on: true}
	out, err := runWith(t, nil, g, "cast", "groups")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"google home: linked",
		`g1  "Downstairs"  member  ready  led by "Kitchen speaker"`,
		`g2  "Upstairs"  not a member`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("cast groups said %q, missing %q", out, want)
		}
	}
	if _, err := runWith(t, nil, g, "cast", "groups", "sweep"); err != nil || !g.swept {
		t.Errorf("cast groups sweep: %v, swept %t", err, g.swept)
	}
	if _, err := runWith(t, nil, g, "cast", "groups", "register"); err != nil || g.register != 1 {
		t.Errorf("cast groups register: %v, registered %d", err, g.register)
	}
}

func TestCastGroupsWithMultizoneOff(t *testing.T) {
	g := &fakeGroups{}
	if out, err := runWith(t, nil, g, "cast", "groups"); err != nil ||
		strings.TrimSpace(out) != "speaker groups: off" {
		t.Errorf("cast groups said %q, %v", out, err)
	}
	if _, err := runWith(t, nil, g, "cast", "groups", "register"); err == nil || g.register != 0 {
		t.Error("cast groups register ran with speaker groups off")
	}
	if _, err := runWith(t, nil, g, "cast", "page"); err == nil {
		t.Error("cast page exists without a page")
	}
}

func TestTheCastGroupReadsAndDrivesThePage(t *testing.T) {
	p := &fakePage{}
	page := func() Page { return p }

	if out, err := run(t, page, "cast", "page"); err != nil || !strings.Contains(out, "app Plex") {
		t.Fatalf("cast page said %q, %v", out, err)
	}
	if out, err := run(t, page, "cast", "page", "eval", "6", "*", "7"); err != nil ||
		strings.TrimSpace(out) != "42" || p.asked != "6 * 7" {
		t.Fatalf("cast page eval said %q, %v, and asked the page %q", out, err, p.asked)
	}
	if out, err := run(t, page, "cast", "trace", "on"); err != nil || !p.tracing ||
		strings.TrimSpace(out) != "on" {
		t.Fatalf("cast trace on said %q, %v; tracing %t", out, err, p.tracing)
	}
	if _, err := run(t, page, "cast", "trace", "sideways"); err == nil {
		t.Error("cast trace took a word that is neither on nor off")
	}
}

func TestTheCastGroupSaysWhenNoReceiverRuns(t *testing.T) {
	if _, err := run(t, func() Page { return nil }, "cast", "page"); err == nil {
		t.Error("cast page answered with no receiver running")
	}
}
