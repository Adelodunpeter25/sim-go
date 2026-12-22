package android

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/Adelodunpeter25/sim-go/internal/driver"
)

// LaunchWith starts the launcher activity with intent extras, optionally after
// wiping app data. Without options it is Launch.
func (d Driver) LaunchWith(ctx context.Context, id, pkg string, opts driver.LaunchOptions) (string, error) {
	extras, err := extraArgs(opts.Extras)
	if err != nil {
		return "", err
	}
	if !opts.Fresh && len(extras) == 0 {
		return d.Launch(ctx, id, pkg)
	}
	if packageDisabled(ctx, id, pkg) {
		return "", fmt.Errorf("%w: %s is disabled (slim-disabled; call Restore or reboot without slim)", ErrPackageDisabled, pkg)
	}
	// Resolve before wiping, so a bad package name destroys nothing.
	out, err := adb(ctx, "-s", id, "shell", "cmd", "package", "resolve-activity", "--brief",
		"-a", "android.intent.action.MAIN", "-c", "android.intent.category.LAUNCHER", shQuote(pkg))
	if err != nil {
		return "", err
	}
	lines := strings.Fields(string(out))
	if len(lines) == 0 || !strings.Contains(lines[len(lines)-1], "/") {
		return "", fmt.Errorf("no launchable activity for %q (is it installed?)", pkg)
	}
	component := lines[len(lines)-1]
	if opts.Fresh {
		out, err := adb(ctx, "-s", id, "shell", "pm", "clear", shQuote(pkg))
		if err != nil {
			return "", err
		}
		if !strings.Contains(string(out), "Success") {
			return "", fmt.Errorf("pm clear %s: %s", pkg, strings.TrimSpace(string(out)))
		}
	}
	// -S stops a running instance so onCreate sees the extras.
	args := []string{"-s", id, "shell", "am", "start", "-S", "-W",
		"-a", "android.intent.action.MAIN", "-c", "android.intent.category.LAUNCHER", "-n", shQuote(component)}
	out, err = adb(ctx, append(args, extras...)...)
	if err != nil {
		return "", err
	}
	// am start exits 0 on most failures.
	if strings.Contains(string(out), "Error:") {
		return "", fmt.Errorf("am start %s: %s", component, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

// extraArgs renders extras as am flags, quoted for the device shell.
func extraArgs(extras map[string]any) ([]string, error) {
	keys := make([]string, 0, len(extras))
	for k := range extras {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var args []string
	for _, k := range keys {
		var flag, value string
		switch v := extras[k].(type) {
		case string:
			flag, value = "--es", v
		case bool:
			flag, value = "--ez", fmt.Sprint(v)
		case int, int32:
			flag, value = "--ei", fmt.Sprint(v)
		case int64:
			flag, value = "--el", fmt.Sprint(v)
		case float64: // every JSON number
			switch {
			case v != math.Trunc(v):
				flag, value = "--ef", fmt.Sprint(v)
			case v >= math.MinInt32 && v <= math.MaxInt32:
				flag, value = "--ei", fmt.Sprintf("%.0f", v)
			default:
				flag, value = "--el", fmt.Sprintf("%.0f", v)
			}
		default:
			return nil, fmt.Errorf("extra %q: unsupported type %T (want string, bool or number)", k, v)
		}
		args = append(args, flag, shQuote(k), shQuote(value))
	}
	return args, nil
}
