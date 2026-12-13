package sdk

import "testing"

func TestCapabilities(t *testing.T) {
	c := New()
	and, ok := c.Capabilities("android")
	if !ok || !and.AX || and.AXBackend != "uiautomator" {
		t.Fatalf("bad android caps: %+v", and)
	}
	ios, ok := c.Capabilities("ios")
	if !ok || !ios.AX || len(ios.Unsupported) == 0 {
		t.Fatalf("bad ios caps: %+v", ios)
	}
	if _, ok := c.Capabilities("windows"); ok {
		t.Fatal("unknown platform should not have caps")
	}
}
