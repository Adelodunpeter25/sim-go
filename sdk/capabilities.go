package sdk

// Capability describes one platform's agent-facing feature set.
// Hosts introspect this instead of hardcoding platform quirks.
type Capability struct {
	Platform    string
	AX          bool // accessibility-tree snapshots available
	AXBackend   string
	Interactive []string // supported action verbs on AX targets
	Unsupported []string // known gaps on this platform
}

// Capabilities returns the supported agent-control feature matrix.
func (c *Client) Capabilities(platform string) (Capability, bool) {
	switch platform {
	case "android":
		return Capability{
			Platform:    "android",
			AX:          true,
			AXBackend:   "uiautomator",
			Interactive: []string{"snapshot", "find", "tap", "fill", "press", "wait", "assert"},
			Unsupported: []string{},
		}, true
	case "ios":
		return Capability{
			Platform:    "ios",
			AX:          true,
			AXBackend:   "idb_companion accessibility_info",
			Interactive: []string{"snapshot", "find", "tap", "fill", "press", "wait", "assert"},
			Unsupported: []string{"back", "menu", "volume-up", "volume-down", "app-switcher"},
		}, true
	}
	return Capability{}, false
}
