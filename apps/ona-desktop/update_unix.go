//go:build linux || darwin

package main

// After an update on Linux and the Mac: the new Ona started by the old one,
// which quits; the new one waits for it to be gone before it opens, so the
// one-copy lock lets it in.

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"time"
)

// afterEnv: the process an updated Ona waits for, set by startUpdated
const afterEnv = "ONA_AFTER_PID"

// startUpdated: the new Ona (exe) started in its own session, so it
// outlives this one, with this one's data folder; this Ona quits a second
// later
func startUpdated(exe string, quit func()) error {
	var args []string
	if dataFlag != "" {
		args = append(args, "-data", dataFlag)
	}
	cmd := exec.Command(exe, args...)
	cmd.Env = append(os.Environ(), fmt.Sprintf("%s=%d", afterEnv, os.Getpid()))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("the new Ona is in place but didn't start (%v): open it again yourself", err)
	}
	time.AfterFunc(time.Second, quit)
	return nil
}

// waitForPrevious: an updated Ona's first step, before the one-copy lock:
// the Ona it replaces quits a second after starting it. At most 30 s.
func waitForPrevious() {
	pid, err := strconv.Atoi(os.Getenv(afterEnv))
	os.Unsetenv(afterEnv)
	if err != nil || pid <= 1 {
		return
	}
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		// Signal 0 only asks whether it's there
		if syscall.Kill(pid, 0) == syscall.ESRCH {
			return
		}
	}
}
