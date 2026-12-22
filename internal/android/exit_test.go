package android

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestExitExplainsDeadEmulator(t *testing.T) {
	ch := make(chan error, 1)
	ch <- errors.New("signal: killed")
	watchExit("Test_AVD", "emulator-5999", "", ch)
	for i := 0; ExitError("emulator-5999") == nil && i < 100; i++ {
		time.Sleep(time.Millisecond)
	}
	defer forgetExit("Test_AVD", "emulator-5999")
	err := explainExit([]string{"-s", "emulator-5999"}, errors.New("device 'emulator-5999' not found"))
	if !strings.Contains(err.Error(), "signal: killed") {
		t.Fatalf("got %v", err)
	}
}
