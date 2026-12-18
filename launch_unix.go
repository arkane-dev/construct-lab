//go:build !windows

package main

import (
	"os/exec"
	"syscall"
	"time"
)

// ownGroup puts the program in its own process group, so stopping it stops what it started.
func ownGroup(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

func killGroup(cmd *exec.Cmd, done <-chan struct{}) {
	if cmd.Process == nil {
		return
	}
	// Interrupt first, so Python can run its cleanup and mlflow can end the run.
	syscall.Kill(-cmd.Process.Pid, syscall.SIGINT)
	go func(pid int) {
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			syscall.Kill(-pid, syscall.SIGKILL)
		}
	}(cmd.Process.Pid)
}

func hideWindow(cmd *exec.Cmd) {}
