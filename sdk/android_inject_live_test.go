//go:build live

package sdk_test

import (
	"context"
	"os/exec"
	"strings"
	"testing"

	simgosdk "github.com/Adelodunpeter25/sim-go/sdk"
)

func TestTypeNoInjection(t *testing.T) {
	c := simgosdk.New()
	defer c.Close()
	_ = exec.Command("adb", "-s", "emulator-5554", "shell", "rm", "-f", "/sdcard/pwned").Run()
	if err := c.Type(context.Background(), "android", "emulator-5554", "a;touch /sdcard/pwned"); err != nil {
		t.Fatal(err)
	}
	out, _ := exec.Command("adb", "-s", "emulator-5554", "shell", "ls", "/sdcard/pwned").CombinedOutput()
	if !strings.Contains(string(out), "No such file") {
		t.Fatalf("injection executed: %s", out)
	}
}
