//go:build live

package sdk_test

import (
	"context"
	"testing"
	"time"

	simgosdk "github.com/Adelodunpeter25/sim-go/sdk"
)

// TestAXSessionLive exercises the AX loop against a booted emulator.
// Run with:  SIM_GO_LIVE_ANDROID_ID=emulator-5554 go test -tags live ./sdk -run TestAXSessionLive -v
func TestAXSessionLive(t *testing.T) {
	id := "emulator-5554"
	if v := simgosdk.LiveAndroidID(); v != "" {
		id = v
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c := simgosdk.New()
	defer c.Close()

	booted, err := c.IsBooted(ctx, "android", id)
	if err != nil || !booted {
		t.Skipf("android device %s not booted: %v", id, err)
	}
	s, err := c.Session(ctx, "android", id)
	if err != nil {
		t.Fatal(err)
	}

	obs, err := s.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(obs.Nodes) == 0 {
		t.Fatal("empty AX tree")
	}
	if obs.Quality == simgosdk.AXUnavailable {
		t.Fatalf("AX unavailable: %s", obs.Warning)
	}
	t.Logf("AX nodes=%d quality=%s", len(obs.Nodes), obs.Quality)
	t.Logf("compact:\n%s", obs.Text(20))

	// Find a targetable node and tap it via ref with settle.
	var target *simgosdk.AXNode
	for i := range obs.Nodes {
		if obs.Nodes[i].Targetable && obs.Nodes[i].Bounds.Valid() {
			target = &obs.Nodes[i]
			break
		}
	}
	if target == nil {
		t.Fatal("no targetable node found in live AX tree")
	}
	t.Logf("tapping %s %q at center", target.Ref, target.Label)
	res, err := s.Tap(ctx, simgosdk.Ref(target.Ref), simgosdk.ActionOptions{Settle: true, Timeout: 15 * time.Second})
	if err != nil {
		t.Fatalf("tap by ref: %v", err)
	}
	if !res.Applied || res.Diff == nil || res.Observation == nil {
		t.Fatalf("bad settle result: %+v", res)
	}
	t.Logf("settled generation=%d diff.added=%d diff.removed=%d", res.Generation, len(res.Diff.Added), len(res.Diff.Removed))

	// A fresh frame from settle minted new refs; the old plain ref must not be
	// authorized against it (new generation, old body no longer issued).
	if _, err := s.Tap(ctx, simgosdk.Ref(target.Ref), simgosdk.ActionOptions{}); err == nil {
		t.Fatal("stale ref was accepted after settle")
	} else {
		t.Logf("stale ref rejected as expected: %v", err)
	}
}
