package idb

import (
	"context"
	"os"
	"os/exec"
	"sync/atomic"
	"testing"
	"time"
)

// TestHelperExit is the child of the tests below: it ends at once.
func TestHelperExit(t *testing.T) {
	if os.Getenv("SIM_GO_TEST_EXIT") == "1" {
		os.Exit(3)
	}
}

func startHelper(t *testing.T) *process {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperExit$")
	cmd.Env = append(os.Environ(), "SIM_GO_TEST_EXIT=1")
	p, err := startProcess(cmd)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func waitExited(t *testing.T, p *process) {
	t.Helper()
	select {
	case <-p.done:
	case <-time.After(10 * time.Second):
		t.Fatal("a dead child still counts as running")
	}
	if !p.exited() {
		t.Fatal("exited() is false after the child ended")
	}
}

func TestWaitReadyFailsFastWhenCompanionDies(t *testing.T) {
	port, err := freePort()
	if err != nil {
		t.Fatal(err)
	}
	s := &Session{process: startHelper(t), port: port}
	waitExited(t, s.process)
	start := time.Now()
	if err := s.waitReady(30 * time.Second); err == nil {
		t.Fatal("want an error")
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("took %s to notice a dead companion", took)
	}
	s.Close() // killing a process that already ended must not hang
}

func TestPoolReplacesDeadCompanion(t *testing.T) {
	var n int32
	p := fakePool(time.Hour, &n)
	a, err := p.Acquire(context.Background(), "u1")
	if err != nil {
		t.Fatal(err)
	}
	a.Session.process = startHelper(t)
	waitExited(t, a.Session.process)
	b, err := p.Acquire(context.Background(), "u1")
	if err != nil {
		t.Fatal(err)
	}
	if a.Session == b.Session || atomic.LoadInt32(&n) != 2 {
		t.Fatalf("dead companion was reused, starts=%d", n)
	}
}
