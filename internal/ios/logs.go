package ios

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/Adelodunpeter25/sim-go/internal/driver"
)

// LaunchWith passes extras as "-key value" arguments, which iOS apps read
// through UserDefaults. A data wipe has no simctl equivalent.
func (d Driver) LaunchWith(ctx context.Context, udid, bundle string, opts driver.LaunchOptions) (string, error) {
	if opts.Fresh {
		return "", fmt.Errorf("ios: fresh start is not supported (uninstall and install the app instead)")
	}
	args := []string{"simctl", "launch", "--terminate-running-process", udid, bundle}
	keys := make([]string, 0, len(opts.Extras))
	for k := range opts.Extras {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		args = append(args, "-"+k, fmt.Sprint(opts.Extras[k]))
	}
	out, err := xcrun(ctx, args...)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// Logs reads the simulator's unified log. An app is matched by the last
// component of its bundle ID against the process name and subsystem.
func (Driver) Logs(ctx context.Context, udid string, opts driver.LogOptions) (string, error) {
	opts = opts.WithDefaults()
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	args := []string{"simctl", "spawn", udid, "log", "show", "--style", "compact",
		"--last", fmt.Sprintf("%ds", int(opts.Since.Seconds()))}
	var preds []string
	if opts.App != "" {
		if strings.ContainsAny(opts.App, `"\`) {
			return "", fmt.Errorf("invalid bundle id %q", opts.App)
		}
		name := opts.App[strings.LastIndex(opts.App, ".")+1:]
		preds = append(preds, fmt.Sprintf(`(process CONTAINS[c] "%s" OR subsystem BEGINSWITH "%s")`, name, opts.App))
	}
	if opts.CrashesOnly {
		preds = append(preds, "messageType == fault")
	}
	if len(preds) > 0 {
		args = append(args, "--predicate", strings.Join(preds, " AND "))
	}
	out, err := xcrun(ctx, args...)
	if err != nil {
		return "", err
	}
	lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	if len(lines) > opts.Lines {
		lines = lines[len(lines)-opts.Lines:]
	}
	return strings.Join(lines, "\n"), nil
}
