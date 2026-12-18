//go:build windows

package main

import (
	"os/exec"
	"strconv"
	"syscall"
)

func ownGroup(cmd *exec.Cmd) {}

// killGroup ends the program and its children: taskkill /T walks the process tree.
func killGroup(cmd *exec.Cmd, _ <-chan struct{}) {
	if cmd.Process == nil {
		return
	}
	kill := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid))
	hideWindow(kill)
	kill.Run()
}

// hideWindow keeps a console program (uv, git, ssh, the language server) from opening a
// console window. The app is a GUI program, so Windows would give each one its own.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}
