package driver

import "time"

// LaunchOptions tunes a launch. The zero value is a plain launch.
type LaunchOptions struct {
	// Extras are Android intent extras (string, bool or number values). On iOS
	// they are passed as "-key value" launch arguments.
	Extras map[string]any
	// Fresh wipes the app's data before launching. Destructive.
	Fresh bool
}

// LogOptions filters device logs. Zero values mean no filter, except Since
// (5m) and Lines (200).
type LogOptions struct {
	App         string // package or bundle ID
	Since       time.Duration
	Lines       int // newest lines kept
	CrashesOnly bool
}

// WithDefaults fills unset bounds.
func (o LogOptions) WithDefaults() LogOptions {
	if o.Since <= 0 {
		o.Since = 5 * time.Minute
	}
	if o.Lines <= 0 {
		o.Lines = 200
	}
	return o
}
