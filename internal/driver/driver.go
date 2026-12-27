package driver

import (
	"context"

	"github.com/Adelodunpeter25/sim-go/internal/ax"
)

// Device is one emulator/simulator, normalized across platforms.
type Device struct {
	Platform string `json:"platform"` // "ios" or "android"
	ID       string `json:"id"`       // UDID (ios) or serial/AVD (android)
	Name     string `json:"name"`
	State    string `json:"state"` // "Booted"/"Shutdown" (ios) or "device"/"offline"/"avd" (android)
	OS       string `json:"os,omitempty"`
}

// Driver talks to one platform's toolchain.
// Implementations must be safe for mac+linux; ios returns
// an error on linux where xcrun/simctl does not exist.
type Driver interface {
	Name() string
	// Available reports whether the toolchain exists (xcrun, adb, ...).
	Available(ctx context.Context) error
	List(ctx context.Context) ([]Device, error)
	Boot(ctx context.Context, id string) error
	// BootEnv boots with per-call environment overrides applied on top of
	// the process environment (BootOptions.Env, filtered by the caller).
	// Drivers that cannot use them ignore env entirely.
	BootEnv(ctx context.Context, id string, env map[string]string) error
	Shutdown(ctx context.Context, id string) error
	// Slim disables background bloat (fixed profile, see internal/slim).
	Slim(ctx context.Context, id string) error
	// Restore re-enables what Slim disabled.
	Restore(ctx context.Context, id string) error

	// Launch starts an app (iOS bundle ID, Android package) and returns
	// the process/pid line reported by the platform tool.
	Launch(ctx context.Context, id, app string) (string, error)
	// LaunchWith is Launch with extras and an optional data wipe.
	LaunchWith(ctx context.Context, id, app string, opts LaunchOptions) (string, error)
	// Logs returns recent device log lines, oldest first.
	Logs(ctx context.Context, id string, opts LogOptions) (string, error)
	// Terminate stops an app.
	Terminate(ctx context.Context, id, app string) error
	// Install sideloads an app package (.app dir for ios, .apk for android).
	Install(ctx context.Context, id, appPath string) error
	// Uninstall removes an app.
	Uninstall(ctx context.Context, id, app string) error
	// IsInstalled reports whether an app is present.
	IsInstalled(ctx context.Context, id, app string) (bool, error)

	// Press is a unified hardware/software button: home, back, lock, power,
	// volume-up, volume-down, menu, app-switcher (Android only). Platforms without a mapping return an
	// explicit unsupported error instead of guessing.
	Press(ctx context.Context, id, button string) error

	// Normalize makes screenshots deterministic: fixed status bar on iOS,
	// zeroed animation scales on Android. Appearance and content untouched.
	Normalize(ctx context.Context, id string) error

	// SetAppearance switches the UI between "dark" and "light".
	SetAppearance(ctx context.Context, id, mode string) error

	// Appearance reports the current mode: "dark" or "light". Android may
	// instead return "auto", "custom_schedule" or "custom_bedtime" when the
	// device follows a schedule.
	Appearance(ctx context.Context, id string) (string, error)

	Tap(ctx context.Context, id string, x, y int) error
	Swipe(ctx context.Context, id string, x1, y1, x2, y2, ms int) error
	Type(ctx context.Context, id, text string) error
	Key(ctx context.Context, id, code string) error
	// ClearText empties the focused text field. length is the number of
	// characters it currently shows, used where select-all is unavailable.
	ClearText(ctx context.Context, id string, length int) error
	OpenURL(ctx context.Context, id, url string) error
	Screenshot(ctx context.Context, id, outPath string) error

	// Snapshot captures the platform accessibility tree (no screenshot).
	// Platforms without an AX backend return an explicit error.
	Snapshot(ctx context.Context, id string) (ax.Tree, error)
	// DisplaySize returns the screen size in pixels (Android) or points (iOS).
	DisplaySize(ctx context.Context, id string) (int, int, error)
	// TapNormalized taps at normalized 0..1 coordinates. Each driver converts
	// to its native input space (device pixels on Android, video pixels on iOS).
	TapNormalized(ctx context.Context, id string, x, y float64) error
	// SwipeNormalized swipes between normalized 0..1 points over ms milliseconds.
	// Identical start and end points produce a long press of that duration.
	SwipeNormalized(ctx context.Context, id string, x1, y1, x2, y2 float64, ms int) error
}
