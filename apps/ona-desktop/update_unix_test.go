//go:build linux || darwin

package main

import (
	"os"
	"os/exec"
	"strconv"
	"testing"
	"time"
)

// An updated Ona waits for the one it replaces, and no longer
func TestWaitForPrevious(t *testing.T) {
	old := exec.Command("sleep", "1")
	if err := old.Start(); err != nil {
		t.Fatal(err)
	}
	go old.Wait() // gone, not left a zombie
	t.Setenv(afterEnv, strconv.Itoa(old.Process.Pid))
	start := time.Now()
	waitForPrevious()
	if d := time.Since(start); d < 700*time.Millisecond || d > 5*time.Second {
		t.Errorf("waited %v for a process of a second", d)
	}
	if os.Getenv(afterEnv) != "" {
		t.Error("left in the environment")
	}
	// Nothing to wait for
	start = time.Now()
	t.Setenv(afterEnv, "not a pid")
	waitForPrevious()
	if d := time.Since(start); d > 100*time.Millisecond {
		t.Errorf("waited %v for nothing", d)
	}
}
