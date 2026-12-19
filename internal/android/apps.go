package android

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrPackageDisabled marks a launch/open failure caused by a disabled
// package (typically slim-disabled). The sdk re-exports this as
// sdk.ErrPackageDisabled; hosts should match either via errors.Is on the
// sdk sentinel after the sdk wrap.
var ErrPackageDisabled = errors.New("package disabled")

// packageDisabled reports whether pkg is currently disabled on the device
// (pm list packages -d). Best-effort: any adb failure reads as not-disabled
// so normal launch errors surface unchanged.
func packageDisabled(ctx context.Context, id, pkg string) bool {
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := adb(cctx, "-s", id, "shell", "pm", "list", "packages", "-d", pkg)
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.TrimSpace(line) == "package:"+pkg {
			return true
		}
	}
	return false
}

// Launch starts a package's launcher activity (no activity name needed).
func (d Driver) Launch(ctx context.Context, id, pkg string) (string, error) {
	if packageDisabled(ctx, id, pkg) {
		return "", fmt.Errorf("%w: %s is disabled (slim-disabled; call Restore or reboot without slim)", ErrPackageDisabled, pkg)
	}
	out, err := adb(ctx, "-s", id, "shell", "monkey", "-p", pkg, "-c", "android.intent.category.LAUNCHER", "1")
	if err != nil {
		// monkey exit-252 dumps are unhelpful; if the package is disabled
		// (race with preflight, or pm -d missed it) say so plainly.
		if packageDisabled(ctx, id, pkg) {
			return "", fmt.Errorf("%w: %s is disabled (slim-disabled; call Restore or reboot without slim): %w", ErrPackageDisabled, pkg, err)
		}
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func (d Driver) Terminate(ctx context.Context, id, pkg string) error {
	_, err := adb(ctx, "-s", id, "shell", "am", "force-stop", pkg)
	return err
}

func (d Driver) Install(ctx context.Context, id, apkPath string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	_, err := adb(ctx, "-s", id, "install", "-r", apkPath)
	return err
}

func (d Driver) Uninstall(ctx context.Context, id, pkg string) error {
	_, err := adb(ctx, "-s", id, "uninstall", pkg)
	return err
}

// IsInstalled checks `pm path`: empty output means absent.
func (d Driver) IsInstalled(ctx context.Context, id, pkg string) (bool, error) {
	out, err := adb(ctx, "-s", id, "shell", "pm", "path", pkg)
	if err != nil {
		return false, nil // device unreachable/absent package both read as not installed
	}
	return strings.Contains(string(out), "package:"), nil
}
