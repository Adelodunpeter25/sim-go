package android

import (
	"fmt"
	"strings"
	"sync"
)

// exits remembers emulators this process booted that have since died, keyed by
// both serial and AVD name, so later adb failures can say why.
var exits sync.Map // string -> error

// watchExit waits for a booted emulator to end. A clean exit (Shutdown) is not
// recorded.
func watchExit(avd, serial, logPath string, waitCh <-chan error) {
	go func() {
		err := <-waitCh
		if err == nil {
			return
		}
		died := fmt.Errorf("emulator %s (%s) exited after boot: %w; emulator log: %s; tail:\n%s", avd, serial, err, logPath, logTail(logPath))
		exits.Store(avd, died)
		exits.Store(serial, died)
	}()
}

func forgetExit(ids ...string) {
	for _, id := range ids {
		exits.Delete(id)
	}
}

// ExitError reports why the emulator known as id (serial or AVD name) died, or
// nil if this process saw no crash.
func ExitError(id string) error {
	if v, ok := exits.Load(id); ok {
		return v.(error)
	}
	return nil
}

// explainExit adds the crash report to an adb failure on a dead emulator.
func explainExit(args []string, err error) error {
	if len(args) > 1 && args[0] == "-s" && strings.Contains(err.Error(), "not found") {
		if died := ExitError(args[1]); died != nil {
			return fmt.Errorf("%w: %w", err, died)
		}
	}
	return err
}
