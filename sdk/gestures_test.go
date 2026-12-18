package sdk

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Adelodunpeter25/sim-go/internal/ax"
)

func init() { settleInterval = time.Millisecond }

func btn(label string) ax.Node {
	return ax.Node{Role: "button", Label: label, Targetable: true, Enabled: true, Bounds: ax.Rect{X: 0.1, Y: 0.5, W: 0.2, H: 0.05}}
}

func TestSettleWaitsForStableTree(t *testing.T) {
	a := ax.Tree{Quality: ax.QualityFull, Nodes: []ax.Node{btn("A")}}
	b := ax.Tree{Quality: ax.QualityFull, Nodes: []ax.Node{btn("B")}}
	c := ax.Tree{Quality: ax.QualityFull, Nodes: []ax.Node{btn("C")}}
	d := &fakeDriver{tree: a}
	s := newTestSession(t, d)
	obs, _ := s.Snapshot(context.Background())
	d.seq = []ax.Tree{b, c, c} // transition, then stable
	res, err := s.Tap(context.Background(), Ref(obs.Nodes[0].Ref), ActionOptions{Settle: true})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Settled || res.Observation.Nodes[0].Label != "C" {
		t.Fatalf("want settled on C, got settled=%v %+v", res.Settled, res.Observation.Nodes)
	}
	if len(res.Diff.Added) != 1 || len(res.Diff.Removed) != 1 {
		t.Fatalf("bad diff %+v", res.Diff)
	}
}

func TestSettleTimeoutReportsUnsettled(t *testing.T) {
	mk := func(l string) ax.Tree { return ax.Tree{Quality: ax.QualityFull, Nodes: []ax.Node{btn(l)}} }
	d := &fakeDriver{tree: mk("A")}
	s := newTestSession(t, d)
	obs, _ := s.Snapshot(context.Background())
	for i := 0; i < 200; i++ { // never stable
		d.seq = append(d.seq, mk(string(rune('a'+i%26))+string(rune('A'+i/26))))
	}
	res, err := s.Tap(context.Background(), Ref(obs.Nodes[0].Ref), ActionOptions{Settle: true, Timeout: 30 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if res.Settled || res.Observation == nil {
		t.Fatalf("want unsettled with observation, got %+v", res)
	}
}

type errDriver struct {
	*fakeDriver
	fails int
}

func (e *errDriver) Snapshot(ctx context.Context, id string) (ax.Tree, error) {
	if e.fails > 0 {
		e.fails--
		return ax.Tree{}, errors.New("could not get idle state")
	}
	return e.fakeDriver.Snapshot(ctx, id)
}

func TestSettleRetriesTransientSnapshotErrors(t *testing.T) {
	f := &fakeDriver{tree: ax.Tree{Quality: ax.QualityFull, Nodes: []ax.Node{btn("A")}}}
	e := &errDriver{fakeDriver: f}
	c := &Client{drivers: map[string]Driver{"android": e}}
	s, err := c.Session(context.Background(), "android", "test")
	if err != nil {
		t.Fatal(err)
	}
	obs, _ := s.Snapshot(context.Background())
	e.fails = 3
	res, err := s.Tap(context.Background(), Ref(obs.Nodes[0].Ref), ActionOptions{Settle: true})
	if err != nil || !res.Settled {
		t.Fatalf("want settled after retries, got %+v err=%v", res, err)
	}
}

func TestDiffDuplicatesAndChanged(t *testing.T) {
	old := []ax.Node{{Ref: "@e1", Role: "button", Label: "Dictate"}, {Ref: "@e2", Role: "button", Label: "Dictate"}, {Ref: "@e3", Role: "text-field", Label: "N", Value: "x"}}
	nw := []ax.Node{{Ref: "@e4", Role: "button", Label: "Dictate"}, {Ref: "@e6", Role: "text-field", Label: "N", Value: "xy"}}
	d := diffAX(old, nw)
	if len(d.Changed) != 1 || d.Changed[0].Ref != "@e6" {
		t.Fatalf("changed: %+v", d.Changed)
	}
	if len(d.Removed) != 1 || len(d.Added) != 0 {
		t.Fatalf("removed/added: %+v", d)
	}
}

func TestScrollDirectionIsContentReveal(t *testing.T) {
	d := &fakeDriver{tree: testTree()}
	s := newTestSession(t, d)
	if _, err := s.Scroll(context.Background(), Target{}, Down, 0, ActionOptions{}); err != nil {
		t.Fatal(err)
	}
	sw := d.swipes[0]
	if !(sw[1] > sw[3]) {
		t.Fatalf("scroll down must move finger up, got %v", sw)
	}
	if _, err := s.Scroll(context.Background(), Target{}, "diag", 0, ActionOptions{}); err == nil {
		t.Fatal("want invalid direction error")
	}
}

func TestGestureExpiresFrame(t *testing.T) {
	d := &fakeDriver{tree: testTree()}
	s := newTestSession(t, d)
	obs, _ := s.Snapshot(context.Background())
	if _, err := s.Swipe(context.Background(), Ref(obs.Nodes[1].Ref), Left, ActionOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Tap(context.Background(), Ref(obs.Nodes[0].Ref), ActionOptions{}); !errors.Is(err, ErrRefExpired) {
		t.Fatalf("want ErrRefExpired, got %v", err)
	}
	if sw := d.swipes[0]; !(sw[0] > sw[2]) {
		t.Fatalf("swipe left must decrease x: %v", sw)
	}
}

func TestLongPressUsesSamePointAndDuration(t *testing.T) {
	d := &fakeDriver{tree: testTree()}
	s := newTestSession(t, d)
	obs, _ := s.Snapshot(context.Background())
	if _, err := s.LongPress(context.Background(), Ref(obs.Nodes[0].Ref), time.Second, ActionOptions{}); err != nil {
		t.Fatal(err)
	}
	sw := d.swipes[0]
	if sw[0] != sw[2] || sw[1] != sw[3] || sw[4] != 1000 {
		t.Fatalf("bad long press %v", sw)
	}
}

func TestScrollToFindsElement(t *testing.T) {
	top := ax.Tree{Quality: ax.QualityFull, Nodes: []ax.Node{btn("Top")}}
	far := ax.Tree{Quality: ax.QualityFull, Nodes: []ax.Node{btn("Top"), btn("Target")}}
	d := &fakeDriver{}
	d.seq = []ax.Tree{top, top, far, far}
	s := newTestSession(t, d)
	obs, err := s.ScrollTo(context.Background(), "text=Target", Down, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.swipes) != 1 || len(obs.Nodes) != 2 {
		t.Fatalf("swipes=%d nodes=%d", len(d.swipes), len(obs.Nodes))
	}
}

func TestScrollToStopsWhenScreenStatic(t *testing.T) {
	d := &fakeDriver{tree: ax.Tree{Quality: ax.QualityFull, Nodes: []ax.Node{btn("Top")}}}
	s := newTestSession(t, d)
	_, err := s.ScrollTo(context.Background(), "text=Nope", Down, 8)
	if !errors.Is(err, ErrTargetNotFound) {
		t.Fatalf("want not found, got %v", err)
	}
	if len(d.swipes) > 1 {
		t.Fatalf("should stop at end of content, swiped %d", len(d.swipes))
	}
}

func androidDialog() ax.Tree {
	return ax.Tree{Quality: ax.QualityFull, Nodes: []ax.Node{
		{Role: "static-text", Label: "Allow Camera?", Identifier: "com.android.permissioncontroller:id/permission_message", Bounds: ax.Rect{X: 0.1, Y: 0.4, W: 0.8, H: 0.05}},
		{Role: "button", Label: "While using the app", Identifier: "com.android.permissioncontroller:id/permission_allow_foreground_only_button", Targetable: true, Bounds: ax.Rect{X: 0.1, Y: 0.5, W: 0.8, H: 0.05}},
		{Role: "button", Label: "Don't allow", Identifier: "com.android.permissioncontroller:id/permission_deny_button", Targetable: true, Bounds: ax.Rect{X: 0.1, Y: 0.6, W: 0.8, H: 0.05}},
	}}
}

func TestAlertAcceptDismissAndLabel(t *testing.T) {
	for _, tc := range []struct {
		choice string
		wantY  float64
	}{{AlertAccept, 0.525}, {AlertDismiss, 0.625}, {"don't", 0.625}} {
		d := &fakeDriver{tree: androidDialog()}
		s := newTestSession(t, d)
		if _, err := s.HandleAlert(context.Background(), tc.choice, ActionOptions{}); err != nil {
			t.Fatalf("%s: %v", tc.choice, err)
		}
		if d.lastTap[1] < tc.wantY-0.01 || d.lastTap[1] > tc.wantY+0.01 {
			t.Fatalf("%s tapped y=%v want %v", tc.choice, d.lastTap[1], tc.wantY)
		}
	}
}

func TestAlertInfoAndNotFound(t *testing.T) {
	d := &fakeDriver{tree: androidDialog()}
	s := newTestSession(t, d)
	info, err := s.Alert(context.Background())
	if err != nil || info.Title != "Allow Camera?" || len(info.Buttons) != 2 {
		t.Fatalf("info %+v err %v", info, err)
	}
	d2 := &fakeDriver{tree: testTree()}
	s2 := newTestSession(t, d2)
	if _, err := s2.HandleAlert(context.Background(), AlertAccept, ActionOptions{}); !errors.Is(err, ErrAlertNotFound) {
		t.Fatalf("want ErrAlertNotFound got %v", err)
	}
	if _, err := s.HandleAlert(context.Background(), "banana", ActionOptions{}); !errors.Is(err, ErrTargetNotFound) {
		t.Fatalf("want not found got %v", err)
	}
	if d.taps != 0 {
		t.Fatal("failed choice must not tap")
	}
}

func TestIOSAlertContainer(t *testing.T) {
	tree := ax.Tree{Quality: ax.QualityFull, Nodes: []ax.Node{
		{Role: "alert", Bounds: ax.Rect{X: 0.1, Y: 0.4, W: 0.8, H: 0.2}},
		{Role: "static-text", Label: "Allow notifications?", Bounds: ax.Rect{X: 0.15, Y: 0.42, W: 0.7, H: 0.04}},
		{Role: "button", Label: "Don\u2019t Allow", Bounds: ax.Rect{X: 0.12, Y: 0.55, W: 0.35, H: 0.04}},
		{Role: "button", Label: "Allow", Bounds: ax.Rect{X: 0.52, Y: 0.55, W: 0.35, H: 0.04}},
		{Role: "button", Label: "Behind", Bounds: ax.Rect{X: 0.1, Y: 0.9, W: 0.3, H: 0.04}},
	}}
	d := &fakeDriver{tree: tree}
	s := newTestSession(t, d)
	if _, err := s.HandleAlert(context.Background(), AlertAccept, ActionOptions{}); err != nil {
		t.Fatal(err)
	}
	if d.lastTap[0] < 0.6 {
		t.Fatalf("accept should tap right button, x=%v", d.lastTap[0])
	}
	if _, err := s.HandleAlert(context.Background(), AlertDismiss, ActionOptions{}); err != nil {
		t.Fatal(err)
	}
	if d.lastTap[0] > 0.4 {
		t.Fatalf("dismiss should tap left button, x=%v", d.lastTap[0])
	}
}
