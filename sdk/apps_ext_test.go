package sdk

import (
	"context"
	"testing"
)

func TestScreenshotBytesAndroid(t *testing.T) {
	c := New()
	data, format, err := c.ScreenshotBytes(context.Background(), "android", "emulator-5554")
	if err != nil {
		t.Skipf("no live emulator: %v", err)
	}
	if format != "png" || len(data) < 100 {
		t.Fatalf("bad screenshot: format=%s bytes=%d", format, len(data))
	}
	if len(data) > 8 && string(data[:8]) != "\x89PNG\r\n\x1a\n" {
		t.Fatalf("not a PNG: %x", data[:8])
	}
	t.Logf("screenshot bytes=%d", len(data))
}

func TestCapabilitiesAndroid(t *testing.T) {
	c, ok := New().Capabilities("android")
	if !ok || !c.AX {
		t.Fatalf("bad capabilities: %+v", c)
	}
}
