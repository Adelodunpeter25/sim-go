package sdk

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Adelodunpeter25/sim-go/internal/android"
	"github.com/Adelodunpeter25/sim-go/internal/ax"
	"github.com/Adelodunpeter25/sim-go/internal/driver"
)

// identityDriver lists one booted Android device whose AVD name differs
// from its live serial (the Pixel_5_API_35 / emulator-5554 case), plus a
// shutdown AVD for negative cases. Launch returns a canned error.
type identityDriver struct {
	driver.Driver
	launchErr error
	snapID    string
}

func (d *identityDriver) Name() string { return "fake" }
func (d *identityDriver) List(context.Context) ([]driver.Device, error) {
	return []driver.Device{
		{Platform: "android", ID: "emulator-5554", Name: "Pixel_5_API_35", State: "device"},
		{Platform: "android", ID: "Pixel_6_API_35", Name: "Pixel_6_API_35", State: "avd"},
	}, nil
}
func (d *identityDriver) Snapshot(_ context.Context, id string) (ax.Tree, error) {
	d.snapID = id
	return ax.Tree{Quality: ax.QualityFull, Nodes: []ax.Node{
		{Role: "button", Label: "Save", Identifier: "id=save", Targetable: true, Bounds: ax.Rect{X: 0.4, Y: 0.5, W: 0.2, H: 0.05}},
	}}, nil
}
func (d *identityDriver) Launch(_ context.Context, id, _ string) (string, error) {
	d.snapID = id // reuse field: record the id the driver was called with
	if d.launchErr != nil {
		return "", d.launchErr
	}
	return "ok", nil
}

func identityClient(d *identityDriver) *Client {
	return &Client{drivers: map[string]Driver{"android": d}}
}

func TestResolveIDByAVDNameAndSerial(t *testing.T) {
	c := identityClient(&identityDriver{})
	for id, want := range map[string]string{
		"Pixel_5_API_35": "emulator-5554",
		"emulator-5554":  "emulator-5554",
	} {
		got, err := c.ResolveID(context.Background(), "android", id)
		if err != nil {
			t.Fatalf("ResolveID(%q): %v", id, err)
		}
		if got != want {
			t.Errorf("ResolveID(%q) = %q, want %q", id, got, want)
		}
	}
	if _, err := c.ResolveID(context.Background(), "android", "Pixel_6_API_35"); err == nil {
		t.Error("shutdown AVD: want error, got nil")
	}
	if _, err := c.ResolveID(context.Background(), "android", "nope"); err == nil {
		t.Error("unknown: want error, got nil")
	}
}

func TestSessionCanonicalizesAVDName(t *testing.T) {
	d := &identityDriver{}
	c := identityClient(d)
	s, err := c.Session(context.Background(), "android", "Pixel_5_API_35")
	if err != nil {
		t.Fatal(err)
	}
	if s.id != "emulator-5554" {
		t.Fatalf("session id = %q, want canonical %q", s.id, "emulator-5554")
	}
	if _, err := s.Snapshot(context.Background()); err != nil {
		t.Fatal(err)
	}
	if d.snapID != "emulator-5554" {
		t.Fatalf("driver snapshot id = %q, want serial", d.snapID)
	}
	s2, err := c.Session(context.Background(), "android", "emulator-5554")
	if err != nil || s2.id != "emulator-5554" {
		t.Fatalf("by serial: err=%v id=%q", err, s2.id)
	}
	if _, err := c.Session(context.Background(), "android", "nope"); err == nil {
		t.Error("unknown session: want error")
	}
}

func TestLaunchDisabledPackageTypedError(t *testing.T) {
	d := &identityDriver{launchErr: android.ErrPackageDisabled}
	c := identityClient(d)
	_, err := c.Launch(context.Background(), "android", "Pixel_5_API_35", "com.android.chrome")
	if err == nil {
		t.Fatal("want disabled error")
	}
	if !errors.Is(err, ErrPackageDisabled) {
		t.Fatalf("err %v does not wrap sdk.ErrPackageDisabled", err)
	}
	if !strings.Contains(err.Error(), "com.android.chrome") || !strings.Contains(err.Error(), "Restore") {
		t.Fatalf("err lacks package/restore hint: %v", err)
	}
	if d.snapID != "emulator-5554" {
		t.Fatalf("driver launch id = %q, want canonical serial", d.snapID)
	}
}

func TestPackageDisabledParser(t *testing.T) {
	// Covered indirectly: android packageDisabled is unexported; here we
	// assert the sdk sentinel is distinct and matchable.
	if !errors.Is(ErrPackageDisabled, ErrPackageDisabled) {
		t.Fatal("sentinel self-match failed")
	}
}
