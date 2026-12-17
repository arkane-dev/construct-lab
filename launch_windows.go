//go:build windows

package main

import (
	"os/exec"
	"strconv"
)

func ownGroup(cmd *exec.Cmd) {}

// killGroup ends the program and its children: taskkill /T walks the process tree.
func killGroup(cmd *exec.Cmd, _ <-chan struct{}) {
	if cmd.Process == nil {
		return
	}
	exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
}
