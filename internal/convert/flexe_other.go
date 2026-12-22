//go:build !windows

package convert

import (
	"os"
	"os/exec"
)

// FindFL is the FL Studio to use; "" when there is none. It is only looked for on Windows: elsewhere it can be
// given in the variable FLPTX_FL.
func FindFL() string { return os.Getenv("FLPTX_FL") }

// FLRunning tells whether FL Studio is open.
func FLRunning() bool { return false }

func flCommand(c *exec.Cmd, exe, dir string) { c.Args = []string{exe, "/R", "/Ewav", "/F" + dir} }
