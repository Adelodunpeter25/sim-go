package android

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Adelodunpeter25/sim-go/internal/driver"
)

// Logs reads logcat. App filtering is by the package's uid, which also covers
// processes that have already died.
func (Driver) Logs(ctx context.Context, id string, opts driver.LogOptions) (string, error) {
	opts = opts.WithDefaults()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	// -T takes epoch seconds on the device clock, which may differ from ours.
	now, err := adb(ctx, "-s", id, "shell", "date", "+%s")
	if err != nil {
		return "", err
	}
	var epoch int64
	if _, err := fmt.Sscan(string(now), &epoch); err != nil {
		return "", fmt.Errorf("device clock: unexpected output %q", now)
	}
	args := []string{"-s", id, "logcat", "-d", "-v", "threadtime",
		"-T", fmt.Sprintf("%d.000", epoch-int64(opts.Since.Seconds()))}
	// The crash buffer holds Java and native crashes. Native ones are written
	// by the crash dumper, under its own uid, so filter those by name.
	if opts.CrashesOnly {
		args = append(args, "-b", "crash")
	} else if opts.App != "" {
		out, err := adb(ctx, "-s", id, "shell", "pm", "list", "packages", "-U", shQuote(opts.App))
		if err != nil {
			return "", err
		}
		uid := packageUID(string(out), opts.App)
		if uid == "" {
			return "", fmt.Errorf("package %q is not installed", opts.App)
		}
		args = append(args, "--uid="+uid)
	}
	out, err := adb(ctx, args...)
	if err != nil {
		return "", err
	}
	text := string(out)
	if opts.CrashesOnly && opts.App != "" {
		text = crashesOf(text, opts.App)
	}
	return lastLines(text, opts.Lines), nil
}

// packageUID parses "package:<name> uid:<n>" lines; the list filter is a
// substring match, so compare the name exactly.
func packageUID(out, pkg string) string {
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && f[0] == "package:"+pkg {
			return strings.TrimPrefix(f[1], "uid:")
		}
	}
	return ""
}

// crashesOf keeps the crash reports of pkg's processes. Reports are runs of
// lines from one dumping process (the pid column of threadtime).
func crashesOf(text, pkg string) string {
	var out, report []string
	var pid string
	matched := false
	flush := func() {
		if matched {
			out = append(out, report...)
		}
		report, matched = nil, false
	}
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) < 3 || strings.HasPrefix(line, "-----") {
			continue
		}
		starts := strings.Contains(line, "FATAL EXCEPTION") || strings.Contains(line, "*** *** ***")
		if f[2] != pid || starts {
			flush()
			pid = f[2]
		}
		report = append(report, line)
		// "Process: <pkg>, PID:" for Java, ">>> <pkg> <<<" for native.
		for _, mark := range []string{"Process: " + pkg + ",", "Process: " + pkg + ":", ">>> " + pkg + " <<<", ">>> " + pkg + ":"} {
			if strings.Contains(line, mark) {
				matched = true
			}
		}
	}
	flush()
	return strings.Join(out, "\n")
}

func lastLines(text string, n int) string {
	text = strings.TrimRight(text, "\n")
	lines := strings.Split(text, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
