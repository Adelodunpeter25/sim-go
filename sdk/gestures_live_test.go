//go:build live

package sdk_test

import (
	"context"
	"testing"
	"time"

	simgosdk "github.com/Adelodunpeter25/sim-go/sdk"
)

// TestGesturesLive: open Settings, scroll to a lower entry, settle-diff a tap, go back.
// Run with: SIM_GO_LIVE_ANDROID_ID=emulator-5554 go test -tags live ./sdk -run TestGesturesLive -v
func TestGesturesLive(t *testing.T) {
	id := "emulator-5554"
	if v := simgosdk.LiveAndroidID(); v != "" {
		id = v
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	c := simgosdk.New()
	defer c.Close()
	if ok, err := c.IsBooted(ctx, "android", id); err != nil || !ok {
		t.Skipf("android device %s not booted: %v", id, err)
	}
	if _, err := c.Launch(ctx, "android", id, "com.android.settings"); err != nil {
		t.Fatal(err)
	}
	s, err := c.Session(ctx, "android", id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Wait(ctx, "text=Settings", 15*time.Second); err != nil {
		t.Fatal(err)
	}
	obs, err := s.ScrollTo(ctx, "text=Storage", simgosdk.Down, 12)
	if err != nil {
		t.Fatal(err)
	}
	var ref string
	for _, n := range obs.Nodes {
		if n.Label == "Storage" {
			ref = n.Ref
		}
	}
	res, err := s.Tap(ctx, simgosdk.Ref(ref), simgosdk.ActionOptions{Settle: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("settled=%v added=%d removed=%d", res.Settled, len(res.Diff.Added), len(res.Diff.Removed))
	if !res.Settled || len(res.Diff.Added) == 0 {
		t.Fatalf("expected settled screen change: %+v", res.Diff)
	}
	if _, err := s.Back(ctx, simgosdk.ActionOptions{Settle: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Alert(ctx); err == nil {
		t.Fatal("no dialog expected")
	}
}
