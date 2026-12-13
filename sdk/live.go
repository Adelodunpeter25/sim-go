package sdk

import "os"

// LiveAndroidID returns the device serial for live integration tests.
func LiveAndroidID() string { return os.Getenv("SIM_GO_LIVE_ANDROID_ID") }
