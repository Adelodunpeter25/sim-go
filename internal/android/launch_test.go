package android

import (
	"slices"
	"strings"
	"testing"
)

func TestTypeChunksNeverContainEscape(t *testing.T) {
	for _, s := range []string{"", "abc", "%s", "a%sb%sc", "%%s", "100%"} {
		chunks := typeChunks(s)
		if strings.Join(chunks, "") != s {
			t.Errorf("%q: lossy %q", s, chunks)
		}
		for _, c := range chunks {
			if strings.Contains(c, "%s") {
				t.Errorf("%q: chunk %q holds the escape", s, c)
			}
		}
	}
}

func TestExtraArgs(t *testing.T) {
	got, err := extraArgs(map[string]any{"url": "http://h:1/?a=1&b=2", "on": true, "n": float64(3)})
	want := []string{"--ei", "'n'", "'3'", "--ez", "'on'", "'true'", "--es", "'url'", "'http://h:1/?a=1&b=2'"}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %q, %v", got, err)
	}
	if _, err := extraArgs(map[string]any{"x": []any{}}); err == nil {
		t.Fatal("want unsupported type error")
	}
}

func TestCrashesOf(t *testing.T) {
	log := strings.Join([]string{
		"01-01 10:00:00.000  100  100 E AndroidRuntime: FATAL EXCEPTION: main",
		"01-01 10:00:00.000  100  100 E AndroidRuntime: Process: com.a.app, PID: 100",
		"01-01 10:00:00.000  100  100 E AndroidRuntime: boom-a",
		"01-01 10:00:01.000  200  200 E AndroidRuntime: FATAL EXCEPTION: main",
		"01-01 10:00:01.000  200  200 E AndroidRuntime: Process: com.a.app2, PID: 200",
		"01-01 10:00:01.000  200  200 E AndroidRuntime: boom-b",
	}, "\n")
	got := crashesOf(log, "com.a.app")
	if !strings.Contains(got, "boom-a") || strings.Contains(got, "boom-b") {
		t.Fatalf("got %q", got)
	}
}

func TestPackageUIDExact(t *testing.T) {
	if got := packageUID("package:com.a.app2 uid:2\npackage:com.a.app uid:1\n", "com.a.app"); got != "1" {
		t.Fatalf("got %q", got)
	}
}
