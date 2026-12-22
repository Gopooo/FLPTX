package main

import (
	"os/exec"
	"syscall"
)

// hide keeps a console window from flashing up.
func hide(c *exec.Cmd) *exec.Cmd {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return c
}
