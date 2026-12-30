package android

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/Adelodunpeter25/sim-go/internal/driver"
)

// defaultBootTimeout bounds an Android boot when the caller's ctx has no
// deadline (see resolveBootTimeout).
const defaultBootTimeout = 10 * time.Minute

// defaultRAMMB is the emulator memory when SIM_GO_ANDROID_RAM_MB is unset.
const defaultRAMMB = "6144"

// logTailBytes caps how much emulator output is embedded in a boot error.
const logTailBytes = 4096

// resolveGPU picks the emulator GPU mode. An explicit SIM_GO_ANDROID_GPU
// always wins. Otherwise Linux defaults to software rendering: this driver
// launches headless (-no-window), and -gpu host GL init commonly fails on
// Linux VMs/CI — even when DISPLAY points at a dummy Xvfb (:99 here) with no
// real GL (“Failed to get EGL display. Could not start renderer”). Set
// SIM_GO_ANDROID_GPU=host on a Linux workstation with a real GPU.
//
// The Linux software default is lavapipe when the installed emulator offers it
// (emulator -help-gpu), else swiftshader_indirect. In manual testing lavapipe
// survived an animated WebView card that crashed swiftshader_indirect within
// seconds. Older emulators reject -gpu lavapipe, hence the check.
func resolveGPU(goos, envGPU string, lavapipe bool) string {
	if envGPU != "" {
		return envGPU
	}
	if goos == "linux" {
		if lavapipe {
			return "lavapipe"
		}
		return "swiftshader_indirect"
	}
	return "host"
}

var (
	lavapipeOnce sync.Once
	lavapipeOK   bool
)

// hasLavapipe reports whether the emulator at emu lists the lavapipe GPU mode.
// Checked once per process; any failure reads as unsupported.
func hasLavapipe(emu string) bool {
	lavapipeOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, emu, "-help-gpu").CombinedOutput()
		lavapipeOK = err == nil && lavapipeListed(string(out))
	})
	return lavapipeOK
}

// lavapipeListed finds a mode line such as "     lavapipe   -> Use ...".
func lavapipeListed(help string) bool {
	for _, line := range strings.Split(help, "\n") {
		if f := strings.Fields(line); len(f) > 0 && f[0] == "lavapipe" {
			return true
		}
	}
	return false
}

// resolveBootTimeout picks the boot deadline. SIM_GO_ANDROID_BOOT_TIMEOUT
// (a Go duration such as "5m") wins; next the caller's own deadline, if
// any; otherwise defaultBootTimeout. This replaces the old hardcoded inner
// 4 minutes that fired regardless of the caller's budget.
func resolveBootTimeout(env string, callerRemaining time.Duration, hasDeadline bool) (time.Duration, error) {
	if strings.TrimSpace(env) != "" {
		d, err := time.ParseDuration(strings.TrimSpace(env))
		if err != nil {
			return 0, fmt.Errorf("SIM_GO_ANDROID_BOOT_TIMEOUT=%q: %w", env, err)
		}
		if d <= 0 {
			return 0, fmt.Errorf("SIM_GO_ANDROID_BOOT_TIMEOUT=%q: must be positive", env)
		}
		return d, nil
	}
	if hasDeadline {
		return callerRemaining, nil
	}
	return defaultBootTimeout, nil
}

// nameTimeout bounds one "emu avd name": against an offline or half-booted
// emulator it can otherwise block for a long time.
const nameTimeout = 3 * time.Second

// connected parses "adb devices" into devices named by their serial.
func connected(ctx context.Context) ([]driver.Device, error) {
	out, err := adb(ctx, "devices")
	if err != nil {
		return nil, err
	}
	var devs []driver.Device
	for _, line := range strings.Split(string(out), "\n")[1:] {
		if f := strings.Fields(line); len(f) >= 2 {
			devs = append(devs, driver.Device{Platform: "android", ID: f[0], Name: f[0], State: f[1]})
		}
	}
	return devs, nil
}

// nameEmulators fills in the AVD names, all at once. An emulator that does
// not answer keeps its serial as the name.
func nameEmulators(ctx context.Context, devs []driver.Device) {
	var wg sync.WaitGroup
	for i := range devs {
		if !strings.HasPrefix(devs[i].ID, "emulator-") {
			continue
		}
		wg.Add(1)
		go func(d *driver.Device) {
			defer wg.Done()
			nameCtx, cancel := context.WithTimeout(ctx, nameTimeout)
			defer cancel()
			if avd, err := adb(nameCtx, "-s", d.ID, "emu", "avd", "name"); err == nil {
				// adb appends \r; strip it so names compare equal.
				if n := strings.TrimSpace(strings.SplitN(strings.TrimSpace(string(avd)), "\n", 2)[0]); n != "" {
					d.Name = n
				}
			}
		}(&devs[i])
	}
	wg.Wait()
}

// FindBooted resolves a serial or AVD name to a running device without
// listing AVDs, which starts the emulator binary. A match by serial leaves
// Name as the serial.
func (Driver) FindBooted(ctx context.Context, id string) (driver.Device, bool, error) {
	devs, err := connected(ctx)
	if err != nil {
		return driver.Device{}, false, err
	}
	running := devs[:0]
	for _, d := range devs {
		if d.State != "device" {
			continue
		}
		if d.ID == id {
			return d, true, nil
		}
		running = append(running, d)
	}
	nameEmulators(ctx, running)
	for _, d := range running {
		if d.Name == id {
			return d, true, nil
		}
	}
	return driver.Device{}, false, nil
}

// List returns connected devices (adb devices) plus known AVDs
// (emulator -list-avds) that are not currently booted.
func (Driver) List(ctx context.Context) ([]driver.Device, error) {
	avds := make(chan []string, 1)
	go func() { avds <- listAVDs(ctx) }()
	devs, err := connected(ctx)
	if err != nil {
		return nil, err
	}
	nameEmulators(ctx, devs)
	running := map[string]bool{}
	for _, d := range devs {
		running[d.Name] = true
	}
	for _, avd := range <-avds {
		if !running[avd] {
			running[avd] = true
			devs = append(devs, driver.Device{Platform: "android", ID: avd, Name: avd, State: "avd"})
		}
	}
	return devs, nil
}

func listAVDs(ctx context.Context) []string {
	emu := EmulatorBin()
	if emu == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, emu, "-list-avds").CombinedOutput()
	if err != nil {
		return nil
	}
	return strings.Fields(string(out))
}

// Boot starts an AVD by name headless, then waits for boot_completed.
// Pass the AVD name (ID with State "avd") or an already-connected serial
// (no-op: returns nil if `adb -s <id> shell getprop sys.boot_completed` is 1).
//
// The emulator process is watched: if it exits before boot completes (bad
// GPU/GL init, no acceleration, AVD lock held by a stale instance, …) Boot
// fails immediately with the exit status and the tail of the emulator log
// instead of burning the whole deadline and reporting a generic timeout.
// A timeout/cancelled context kills and reaps the process so it cannot
// orphan and lock-poison the next boot. On success the process is left
// running by design (the caller shuts it down via Shutdown), detached from
// the log file. The deadline comes from SIM_GO_ANDROID_BOOT_TIMEOUT, the
// caller's ctx, or 10m by default.
func (d Driver) Boot(ctx context.Context, id string) error {
	return d.boot(ctx, id, nil)
}

func (d Driver) BootEnv(ctx context.Context, id string, env map[string]string) error {
	return d.boot(ctx, id, env)
}

func (d Driver) boot(ctx context.Context, id string, env map[string]string) error {
	lookup := func(key string) string {
		if v, ok := env[key]; ok {
			return v
		}
		return os.Getenv(key)
	}
	if completed(ctx, id) {
		return nil
	}
	timeout, err := bootTimeoutFrom(ctx, lookup)
	if err != nil {
		return err
	}
	emu := EmulatorBin()
	if emu == "" {
		return fmt.Errorf("emulator not found (install Android SDK emulator or set ANDROID_HOME)")
	}
	ram := lookup("SIM_GO_ANDROID_RAM_MB")
	if ram == "" {
		ram = defaultRAMMB
	}
	gpu := resolveGPU(runtime.GOOS, lookup("SIM_GO_ANDROID_GPU"), runtime.GOOS == "linux" && hasLavapipe(emu))
	args := []string{"-avd", id, "-no-boot-anim", "-no-window", "-no-audio", "-no-metrics", "-gpu", gpu, "-memory", ram}
	// Cold boot only on request; otherwise let the emulator quick-boot.
	if lookup("SIM_GO_ANDROID_COLD") != "" {
		args = append(args, "-no-snapshot")
	}
	logF, _ := os.CreateTemp("", "sim-go-emulator-*.log")
	logPath := ""
	if logF != nil {
		logPath = logF.Name()
	}
	cmd := exec.Command(emu, args...)
	if logF != nil {
		cmd.Stdout = logF
		cmd.Stderr = logF
	}
	if err := cmd.Start(); err != nil {
		if logF != nil {
			_ = logF.Close()
		}
		return fmt.Errorf("start emulator: %w", err)
	}
	// Watch the process: an early exit is the common failure (GL init,
	// accel, lock, snapshot) and must surface in ~seconds, not at deadline.
	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()
	avdNames := map[string]string{} // serial -> AVD name, resolved once each

	fail := func(format string, args ...any) error {
		killAndWait(cmd, waitCh)
		if logF != nil {
			_ = logF.Close()
		}
		args = append(args, logPath, logTail(logPath))
		return fmt.Errorf(format+"; emulator log: %s; tail:\n%s", args...)
	}

	for {
		select {
		case werr := <-waitCh:
			if logF != nil {
				_ = logF.Close()
			}
			return fmt.Errorf("emulator %s exited before boot completed: %v; emulator log: %s; tail:\n%s", id, werr, logPath, logTail(logPath))
		case <-ctx.Done():
			return fail("boot of %s aborted: %w; killed emulator process", id, ctx.Err())
		case <-timer.C:
			return fail("timed out after %s waiting for emulator %s to boot; killed emulator process", timeout, id)
		case <-ticker.C:
		}
		// Fast poll: plain "adb devices" (no emulator -list-avds per tick).
		// Only the requested AVD counts: another emulator may already be up.
		for _, serial := range emulatorSerials(ctx) {
			if nameForSerial(ctx, serial, avdNames) == id && completedIn(ctx, serial, 5*time.Second) {
				forgetExit(id, serial)
				watchExit(id, serial, logPath, waitCh)
				return detachedSuccess(logF)
			}
		}
	}
}

// detachedSuccess leaves the emulator running (by design — Shutdown owns its
// lifecycle) and closes our copy of the log FD; the child keeps its dup and
// keeps writing. The cmd.Wait goroutine stays alive until the emulator
// eventually exits, then simply reaps it.
func detachedSuccess(logF *os.File) error {
	if logF != nil {
		_ = logF.Close()
	}
	return nil
}

// killAndWait terminates the emulator and reaps it. Interrupt first so the
// emulator can save its snapshot/shut down cleanly; escalate to Kill if it
// does not exit promptly. No-op if the process already exited (waitCh drained).
func killAndWait(cmd *exec.Cmd, waitCh <-chan error) {
	if cmd.Process == nil {
		return
	}
	_ = cmd.Process.Signal(os.Interrupt)
	select {
	case <-waitCh:
		return
	case <-time.After(5 * time.Second):
	}
	_ = cmd.Process.Kill()
	<-waitCh
}

// bootTimeoutFrom resolves the boot deadline for ctx (see resolveBootTimeout).
func bootTimeoutFrom(ctx context.Context, lookup func(string) string) (time.Duration, error) {
	remaining, hasDeadline := time.Duration(0), false
	if dl, ok := ctx.Deadline(); ok {
		remaining, hasDeadline = time.Until(dl), true
	}
	return resolveBootTimeout(lookup("SIM_GO_ANDROID_BOOT_TIMEOUT"), remaining, hasDeadline)
}

// emulatorSerials returns serials of adb devices in state "device" that look
// like emulators. Cheap (one adb call) so the boot poll can tick at ~1s.
func emulatorSerials(ctx context.Context) []string {
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := adb(cctx, "devices")
	if err != nil {
		return nil
	}
	var serials []string
	for _, line := range strings.Split(string(out), "\n")[1:] {
		f := strings.Fields(line)
		if len(f) >= 2 && f[1] == "device" && strings.HasPrefix(f[0], "emulator-") {
			serials = append(serials, f[0])
		}
	}
	return serials
}

// nameForSerial resolves (once, then cached) a serial to its AVD name.
func nameForSerial(ctx context.Context, serial string, cache map[string]string) string {
	if n, ok := cache[serial]; ok {
		return n
	}
	nameCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	name := serial
	if avd, err := adb(nameCtx, "-s", serial, "emu", "avd", "name"); err == nil {
		if n := strings.TrimSpace(strings.SplitN(strings.TrimSpace(string(avd)), "\n", 2)[0]); n != "" {
			name = n
			cache[serial] = name
		}
	}
	return name
}

// logTail reads the last ~logTailBytes of the emulator log. Best-effort:
// any failure yields a short placeholder rather than masking the real error.
func logTail(path string) string {
	if path == "" {
		return "(no log captured)"
	}
	f, err := os.Open(path)
	if err != nil {
		return fmt.Sprintf("(log %s unreadable: %v)", path, err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return "(log stat failed)"
	}
	start := int64(0)
	if fi.Size() > logTailBytes {
		start = fi.Size() - logTailBytes
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return "(log seek failed)"
	}
	b, err := io.ReadAll(io.LimitReader(f, logTailBytes))
	if err != nil && len(b) == 0 {
		return "(log read failed)"
	}
	tail := strings.TrimSpace(string(b))
	if tail == "" {
		return "(log empty)"
	}
	return tail
}

func completed(ctx context.Context, serial string) bool {
	return completedIn(ctx, serial, 10*time.Second)
}

func completedIn(ctx context.Context, serial string, within time.Duration) bool {
	ctx, cancel := context.WithTimeout(ctx, within)
	defer cancel()
	out, err := adb(ctx, "-s", serial, "shell", "getprop", "sys.boot_completed")
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(out)) == "1"
}

func (d Driver) Shutdown(ctx context.Context, id string) error {
	serial := id
	// If given an AVD name, resolve to the live serial first.
	if !strings.HasPrefix(id, "emulator-") {
		if devs, err := d.List(ctx); err == nil {
			for _, d := range devs {
				if d.Name == id && strings.HasPrefix(d.ID, "emulator-") {
					serial = d.ID
					break
				}
			}
		}
	}
	if out, err := adb(ctx, "-s", serial, "emu", "kill"); err == nil {
		_ = out
		return nil
	}
	// Fallback for physical devices / odd states: no-op error.
	return fmt.Errorf("could not kill %s (is it a connected emulator?)", id)
}
