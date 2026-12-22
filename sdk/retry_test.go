package sdk

import (
	"context"
	"errors"
	"testing"

	"github.com/Adelodunpeter25/sim-go/internal/ax"
)

type flakyDriver struct {
	*fakeDriver
	failures int
}

func (f *flakyDriver) Snapshot(ctx context.Context, id string) (ax.Tree, error) {
	if f.failures > 0 {
		f.failures--
		return ax.Tree{}, errors.New("could not get idle state")
	}
	return f.fakeDriver.Snapshot(ctx, id)
}

func TestSnapshotRetries(t *testing.T) {
	for failures, ok := range map[int]bool{snapshotAttempts - 1: true, snapshotAttempts: false} {
		d := &flakyDriver{fakeDriver: &fakeDriver{tree: testTree()}, failures: failures}
		c := &Client{drivers: map[string]Driver{"android": d}}
		s, err := c.Session(context.Background(), "android", "test")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Snapshot(context.Background()); (err == nil) != ok {
			t.Errorf("%d failures: err=%v", failures, err)
		}
	}
}
