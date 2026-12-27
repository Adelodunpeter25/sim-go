package android

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestResolveGPU(t *testing.T) {
	for _, tc := range []struct {
		goos, env string
		lavapipe  bool
		want      string
	}{
		{"linux", "", true, "lavapipe"},              // preferred when the emulator has it
		{"linux", "", false, "swiftshader_indirect"}, // older emulators reject lavapipe
		{"linux", "host", true, "host"},              // explicit override wins
		{"linux", "swiftshader_indirect", true, "swiftshader_indirect"},
		{"darwin", "", true, "host"}, // mac default unchanged
		{"darwin", "swiftshader_indirect", false, "swiftshader_indirect"},
		{"windows", "", false, "host"},
	} {
		if got := resolveGPU(tc.goos, tc.env, tc.lavapipe); got != tc.want {
			t.Errorf("resolveGPU(%q, %q, %v) = %q, want %q", tc.goos, tc.env, tc.lavapipe, got, tc.want)
		}
	}
}

func TestLavapipeListed(t *testing.T) {
	help := "     swiftshader          -> Use SwiftShader\n     lavapipe             -> Use Lavapipe software renderer\n"
	if !lavapipeListed(help) {
		t.Error("want lavapipe listed")
	}
	if lavapipeListed("     swiftshader -> x\n  Use lavapipe for something\n") {
		t.Error("prose mention must not count")
	}
}

func TestResolveBootTimeout(t *testing.T) {
	// Env wins over caller deadline.
	if d, err := resolveBootTimeout("2m30s", time.Hour, true); err != nil || d != 150*time.Second {
		t.Errorf("env: d=%v err=%v", d, err)
	}
	// Caller deadline used when env unset.
	if d, err := resolveBootTimeout("", 3*time.Minute, true); err != nil || d != 3*time.Minute {
		t.Errorf("caller: d=%v err=%v", d, err)
	}
	// No env, no deadline -> 10m default.
	if d, err := resolveBootTimeout("", 0, false); err != nil || d != defaultBootTimeout {
		t.Errorf("default: d=%v err=%v", d, err)
	}
	for _, bad := range []string{"soon", "-5s", "0"} {
		if _, err := resolveBootTimeout(bad, 0, false); err == nil {
			t.Errorf("env %q: want error, got nil", bad)
		}
	}
}

func TestLogTail(t *testing.T) {
	p := filepath.Join(t.TempDir(), "emu.log")
	body := strings.Repeat("x", 10000) + "\nFINAL-LINE\n"
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	tail := logTail(p)
	if !strings.Contains(tail, "FINAL-LINE") {
		t.Fatalf("tail missing last line: %q", tail)
	}
	if len(tail) > logTailBytes {
		t.Fatalf("tail too long: %d > %d", len(tail), logTailBytes)
	}
	if got := logTail(p + ".missing"); !strings.Contains(got, "unreadable") {
		t.Fatalf("missing-file tail = %q", got)
	}
	if got := logTail(""); got == "" {
		t.Fatal("empty path: want placeholder")
	}
}
