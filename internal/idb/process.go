package idb

import "os/exec"

// process is a started child that is always reaped. Asking the OS whether the
// pid exists is not enough: a dead child nobody waited for still has one.
type process struct {
	cmd  *exec.Cmd
	done chan struct{} // closed once the child ended and was reaped
}

func startProcess(cmd *exec.Cmd) (*process, error) {
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &process{cmd: cmd, done: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(p.done)
	}()
	return p, nil
}

func (p *process) exited() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

// kill ends the child and waits until it is gone. Safe after it exited.
func (p *process) kill() {
	_ = p.cmd.Process.Kill()
	<-p.done
}
