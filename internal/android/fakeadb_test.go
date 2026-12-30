//go:build !windows

package android

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Adelodunpeter25/sim-go/internal/slim"
)

// fakeSDK installs shell scripts as adb and emulator, and returns a func that
// lists the calls made so far.
func fakeSDK(t *testing.T, adbScript string) func() []string {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	write := func(path, body string) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("#!/bin/sh\necho \"$(basename \"$0\") $*\" >> '"+log+"'\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(dir, "platform-tools", "adb"), adbScript)
	write(filepath.Join(dir, "emulator", "emulator"), "printf 'Pixel_7\\nPixel_8\\n'\n")
	t.Setenv("ANDROID_HOME", dir)
	return func() []string {
		b, _ := os.ReadFile(log)
		return strings.Split(strings.TrimSpace(string(b)), "\n")
	}
}

const twoDevices = `case "$*" in
devices) printf 'List of devices attached\nemulator-5554\tdevice\nemulator-5556\toffline\n' ;;
"-s emulator-5554 emu avd name") printf 'Pixel_7\r\nOK\r\n' ;;
*) echo "error: device offline"; exit 1 ;;
esac
`

func TestSlimRunsOneAdbProcess(t *testing.T) {
	calls := fakeSDK(t, "exit 0\n")
	if err := (Driver{}).Slim(context.Background(), "emulator-5554"); err != nil {
		t.Fatal(err)
	}
	got := calls()
	if len(got) != 1 {
		t.Fatalf("adb ran %d times, want 1", len(got))
	}
	for _, pkg := range slim.AndroidPackages {
		if !strings.Contains(got[0], " "+pkg) {
			t.Errorf("%s was left out", pkg)
		}
	}
}

func TestSlimReportsAnUnreachableDevice(t *testing.T) {
	fakeSDK(t, "echo 'error: device offline'; exit 1\n")
	if (Driver{}).Slim(context.Background(), "emulator-5554") == nil {
		t.Fatal("want an error")
	}
}

func TestFindBooted(t *testing.T) {
	calls := fakeSDK(t, twoDevices)
	for id, want := range map[string]string{"emulator-5554": "emulator-5554", "Pixel_7": "emulator-5554", "emulator-5556": "", "Pixel_8": ""} {
		d, ok, err := (Driver{}).FindBooted(context.Background(), id)
		if err != nil || ok != (want != "") || d.ID != want {
			t.Errorf("FindBooted(%q) = %q, %v, %v", id, d.ID, ok, err)
		}
	}
	for _, c := range calls() {
		if strings.HasPrefix(c, "emulator ") {
			t.Fatal("FindBooted must not start the emulator binary")
		}
	}
}

func TestListNamesRunningDevicesAndAddsAVDs(t *testing.T) {
	fakeSDK(t, twoDevices)
	devs, err := (Driver{}).List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, d := range devs {
		got = append(got, d.ID+"/"+d.Name+"/"+d.State)
	}
	want := "emulator-5554/Pixel_7/device emulator-5556/emulator-5556/offline Pixel_8/Pixel_8/avd"
	if strings.Join(got, " ") != want {
		t.Fatalf("got %v\nwant %s", got, want)
	}
}
