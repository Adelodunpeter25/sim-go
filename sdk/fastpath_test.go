package sdk

import (
	"context"
	"testing"

	"github.com/Adelodunpeter25/sim-go/internal/ax"
)

type idleDriver struct {
	*fakeDriver
	captures int
}

func (d *idleDriver) SnapshotWaitsForIdle() bool { return true }
func (d *idleDriver) Snapshot(ctx context.Context, id string) (ax.Tree, error) {
	d.captures++
	return d.fakeDriver.Snapshot(ctx, id)
}

func TestSettleTakesOneCaptureWhenTheDriverWaits(t *testing.T) {
	d := &idleDriver{fakeDriver: &fakeDriver{tree: testTree()}}
	c := &Client{drivers: map[string]Driver{"android": d}}
	s, err := c.Session(context.Background(), "android", "test")
	if err != nil {
		t.Fatal(err)
	}
	res, err := s.Tap(context.Background(), At(0.5, 0.5), ActionOptions{Settle: true})
	if err != nil || !res.Settled || res.Observation == nil {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if d.captures != 1 {
		t.Fatalf("captures=%d want 1", d.captures)
	}
}

type findDriver struct {
	*identityDriver
	lists int
}

func (d *findDriver) List(ctx context.Context) ([]Device, error) {
	d.lists++
	return d.identityDriver.List(ctx)
}
func (d *findDriver) FindBooted(_ context.Context, id string) (Device, bool, error) {
	if id == "Pixel_5_API_35" || id == "emulator-5554" {
		return Device{Platform: "android", ID: "emulator-5554"}, true, nil
	}
	return Device{}, false, nil
}

func TestBootedLookupSkipsTheFullList(t *testing.T) {
	d := &findDriver{identityDriver: &identityDriver{}}
	c := &Client{drivers: map[string]Driver{"android": d}}
	ctx := context.Background()
	if id, err := c.ResolveID(ctx, "android", "Pixel_5_API_35"); err != nil || id != "emulator-5554" {
		t.Fatalf("id=%q err=%v", id, err)
	}
	if ok, err := c.IsBooted(ctx, "android", "Pixel_5_API_35"); err != nil || !ok {
		t.Fatalf("booted=%v err=%v", ok, err)
	}
	if d.lists != 0 {
		t.Fatalf("listed %d times", d.lists)
	}
	// Shut down and unknown stay distinct.
	if ok, err := c.IsBooted(ctx, "android", "Pixel_6_API_35"); err != nil || ok {
		t.Fatalf("shutdown: booted=%v err=%v", ok, err)
	}
	if _, err := c.IsBooted(ctx, "android", "nope"); err == nil {
		t.Fatal("unknown device: want an error")
	}
}

func TestHubResolveAsksOnePlatform(t *testing.T) {
	h := newStreamHub(func(context.Context) ([]Device, error) {
		t.Fatal("listed every platform for a running device")
		return nil, nil
	})
	h.find = func(_ context.Context, platform, id string) (Device, bool, error) {
		return Device{Platform: platform, ID: "emulator-5554"}, true, nil
	}
	if id, err := h.resolve(context.Background(), "android", "Pixel_7"); err != nil || id != "emulator-5554" {
		t.Fatalf("id=%q err=%v", id, err)
	}
}

// A touch must land on the same point whatever size the video has.
func TestVideoToPoint(t *testing.T) {
	const native, pxPerPoint = 1170, 3.0
	for _, video := range []int{1170, 585} {
		if p := videoToPoint(video/2, video, native, pxPerPoint); p < 194 || p > 196 {
			t.Errorf("middle of a %d px video = %v pt, want about 195", video, p)
		}
		if p := videoToPoint(video, video, native, pxPerPoint); p != 390 {
			t.Errorf("edge of a %d px video = %v pt, want 390", video, p)
		}
	}
}
