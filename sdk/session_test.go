package sdk

import (
	"context"
	"errors"
	"testing"

	"github.com/Adelodunpeter25/sim-go/internal/ax"
	"github.com/Adelodunpeter25/sim-go/internal/driver"
)

// fakeDriver implements driver.Driver with a controllable AX tree and tap log.
type fakeDriver struct {
	driver.Driver
	tree    ax.Tree
	taps    int
	tapErr  error
	types   int
	presses int
	swipes  [][5]float64
	onSwipe func()
	// seq, when set, returns successive trees from Snapshot (last repeats).
	seq     []ax.Tree
	idx     int
	lastTap [2]float64
}

func (f *fakeDriver) Name() string                    { return "fake" }
func (f *fakeDriver) Available(context.Context) error { return nil }
func (f *fakeDriver) List(context.Context) ([]driver.Device, error) {
	return []driver.Device{{Platform: "android", ID: "test", State: "device"}}, nil
}
func (f *fakeDriver) Snapshot(context.Context, string) (ax.Tree, error) {
	if len(f.seq) > 0 {
		t := f.seq[f.idx]
		if f.idx < len(f.seq)-1 {
			f.idx++
		}
		return t, nil
	}
	return f.tree, nil
}
func (f *fakeDriver) TapNormalized(_ context.Context, _ string, x, y float64) error {
	f.lastTap = [2]float64{x, y}
	if f.tapErr != nil {
		return f.tapErr
	}
	f.taps++
	return nil
}
func (f *fakeDriver) SwipeNormalized(_ context.Context, _ string, x1, y1, x2, y2 float64, ms int) error {
	f.swipes = append(f.swipes, [5]float64{x1, y1, x2, y2, float64(ms)})
	if f.onSwipe != nil {
		f.onSwipe()
	}
	return nil
}
func (f *fakeDriver) ClearText(context.Context, string, int) error          { return nil }
func (f *fakeDriver) Type(context.Context, string, string) error            { f.types++; return nil }
func (f *fakeDriver) Press(context.Context, string, string) error           { f.presses++; return nil }
func (f *fakeDriver) DisplaySize(context.Context, string) (int, int, error) { return 1080, 1920, nil }

func newTestSession(t *testing.T, d *fakeDriver) *Session {
	t.Helper()
	c := &Client{drivers: map[string]Driver{"android": d}}
	s, err := c.Session(context.Background(), "android", "test")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func testTree() ax.Tree {
	return ax.Tree{Quality: ax.QualityFull, Nodes: []ax.Node{
		{Role: "button", Label: "Save", Identifier: "id=save", Targetable: true, Bounds: ax.Rect{X: 0.4, Y: 0.5, W: 0.2, H: 0.05}},
		{Role: "text-field", Label: "Name", Identifier: "id=name", Targetable: true, Bounds: ax.Rect{X: 0.1, Y: 0.2, W: 0.8, H: 0.05}},
	}}
}

func TestSnapshotMintsRefsAndFullFrame(t *testing.T) {
	d := &fakeDriver{tree: testTree()}
	s := newTestSession(t, d)
	obs, err := s.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(obs.Nodes) != 2 || obs.Nodes[0].Ref != "@e1" || obs.Nodes[1].Ref != "@e2" {
		t.Fatalf("bad refs: %+v", obs.Nodes)
	}
	if !s.frame.active || s.frame.generation != 1 {
		t.Fatalf("bad frame: %+v", s.frame)
	}
}

func TestTapByRefExpiresFrame(t *testing.T) {
	d := &fakeDriver{tree: testTree()}
	s := newTestSession(t, d)
	obs, _ := s.Snapshot(context.Background())
	ref := obs.Nodes[0].Ref
	res, err := s.Tap(context.Background(), Ref(ref), ActionOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Applied || d.taps != 1 {
		t.Fatalf("tap not applied: %+v taps=%d", res, d.taps)
	}
	if s.frame.active {
		t.Fatal("frame should be expired after tap")
	}
	if _, err := s.Tap(context.Background(), Ref(ref), ActionOptions{}); !errors.Is(err, ErrRefExpired) {
		t.Fatalf("want ErrRefExpired, got %v", err)
	}
}

func TestTapFailedDispatchStillExpiresFrame(t *testing.T) {
	d := &fakeDriver{tree: testTree(), tapErr: errors.New("boom")}
	s := newTestSession(t, d)
	obs, _ := s.Snapshot(context.Background())
	_, err := s.Tap(context.Background(), Ref(obs.Nodes[0].Ref), ActionOptions{})
	if err == nil {
		t.Fatal("expected dispatch error")
	}
	if s.frame.active {
		t.Fatal("frame must expire even when dispatch fails")
	}
}

func TestGenerationMismatch(t *testing.T) {
	d := &fakeDriver{tree: testTree()}
	s := newTestSession(t, d)
	obs, _ := s.Snapshot(context.Background())
	// Second snapshot advances generation.
	_, _ = s.Snapshot(context.Background())
	pinned := obs.Nodes[0].Ref + "-s1"
	_, err := s.Tap(context.Background(), Ref(pinned), ActionOptions{})
	if !errors.Is(err, ErrRefGenerationMismatch) {
		t.Fatalf("want generation mismatch, got %v", err)
	}
}

func TestFindPartialFrameRejectsStaleRef(t *testing.T) {
	d := &fakeDriver{tree: testTree()}
	s := newTestSession(t, d)
	full, _ := s.Snapshot(context.Background())
	_, err := s.Find(context.Background(), "label=Save")
	if err != nil {
		t.Fatal(err)
	}
	// Ref from the prior full snapshot has an older generation; pinned it
	// must be rejected as generation mismatch.
	_, err = s.Tap(context.Background(), Ref(full.Nodes[0].Ref+"-s1"), ActionOptions{})
	if !errors.Is(err, ErrRefGenerationMismatch) {
		t.Fatalf("want generation mismatch for stale ref, got %v", err)
	}
}

func TestSelectorTargetNeedsSnapshot(t *testing.T) {
	d := &fakeDriver{tree: testTree()}
	s := newTestSession(t, d)
	_, err := s.Tap(context.Background(), Select("id=save"), ActionOptions{})
	if err == nil {
		t.Fatal("expected error without snapshot")
	}
}

func TestSettleDiffAndFreshRefs(t *testing.T) {
	d := &fakeDriver{tree: testTree()}
	s := newTestSession(t, d)
	_, _ = s.Snapshot(context.Background())
	res, err := s.Tap(context.Background(), Select("id=save"), ActionOptions{Settle: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Diff == nil || res.Observation == nil {
		t.Fatalf("settle result missing diff/observation: %+v", res)
	}
	if res.Generation != 2 || s.frame.generation != 2 || !s.frame.active {
		t.Fatalf("settle should publish fresh active frame: %+v", res)
	}
	if len(res.Observation.Nodes) != 2 || res.Observation.Nodes[0].Ref != "@e3" {
		t.Fatalf("bad fresh refs: %+v", res.Observation.Nodes)
	}
}

func TestWaitFindsMatchingNode(t *testing.T) {
	d := &fakeDriver{tree: testTree()}
	s := newTestSession(t, d)
	obs, err := s.Wait(context.Background(), "label=save", 1000000000)
	if err != nil {
		t.Fatal(err)
	}
	if obs.Nodes[0].Label != "Save" {
		t.Fatalf("wrong node: %+v", obs.Nodes[0])
	}
}

func TestAssert(t *testing.T) {
	d := &fakeDriver{tree: testTree()}
	s := newTestSession(t, d)
	_, _ = s.Snapshot(context.Background())
	if err := s.Assert(context.Background(), "label=Name"); err != nil {
		t.Fatal(err)
	}
	if err := s.Assert(context.Background(), "label=Missing"); !errors.Is(err, ErrTargetNotFound) {
		t.Fatalf("want not found, got %v", err)
	}
}

func TestPartialFrameAdmission(t *testing.T) {
	d := &fakeDriver{tree: testTree()}
	s := newTestSession(t, d)
	// Manually publish a partial frame to exercise the bounded-scope path.
	tree := testTree()
	only := map[string]bool{}
	obs, err := s.publishLocked(tree, only)
	if err != nil {
		t.Fatal(err)
	}
	// Empty only-map: no ref body is authorized, so any ref fails.
	_, err = s.Tap(context.Background(), Ref(obs.Nodes[0].Ref), ActionOptions{})
	if !errors.Is(err, ErrRefNotIssued) {
		t.Fatalf("want ErrRefNotIssued, got %v", err)
	}
	// Pinned ref also fails because it is outside the issuance set.
	_, err = s.Tap(context.Background(), Ref(obs.Nodes[0].Ref+"-s"+itoa(s.frame.generation)), ActionOptions{})
	if !errors.Is(err, ErrRefNotIssued) {
		t.Fatalf("want ErrRefNotIssued for pinned too, got %v", err)
	}
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		return "-" + string(b)
	}
	return string(b)
}

func TestFillAndPress(t *testing.T) {
	d := &fakeDriver{tree: testTree()}
	s := newTestSession(t, d)
	_, _ = s.Snapshot(context.Background())
	if _, err := s.Fill(context.Background(), Select("id=name"), "hello", ActionOptions{}); err != nil {
		t.Fatal(err)
	}
	if d.taps != 1 || d.types != 1 {
		t.Fatalf("fill: taps=%d types=%d", d.taps, d.types)
	}
	if _, err := s.Press(context.Background(), "back", ActionOptions{}); err != nil {
		t.Fatal(err)
	}
	if d.presses != 1 {
		t.Fatalf("press=%d", d.presses)
	}
}
