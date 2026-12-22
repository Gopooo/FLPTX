package main

import (
	"os/exec"
	"path/filepath"
	goruntime "runtime"
)

// run starts a helper program and collects it when it ends.
func run(c *exec.Cmd) {
	if c.Start() == nil {
		go c.Wait()
	}
}

// openPath opens a file or folder with the program the system uses for it.
func openPath(p string) {
	switch goruntime.GOOS {
	case "windows":
		run(hide(exec.Command("rundll32", "url.dll,FileProtocolHandler", p)))
	case "darwin":
		run(exec.Command("open", p))
	default:
		run(exec.Command("xdg-open", p))
	}
}

// reveal shows a file in its folder.
func reveal(p string) {
	switch goruntime.GOOS {
	case "windows":
		run(hide(exec.Command("explorer", "/select,", p)))
	case "darwin":
		run(exec.Command("open", "-R", p))
	default:
		run(exec.Command("xdg-open", filepath.Dir(p)))
	}
}
