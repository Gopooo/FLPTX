package convert

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
)

// FindFL is the most recent FL Studio of the computer; "" when there is none.
func FindFL() string {
	var l []string
	for _, v := range []string{"ProgramW6432", "ProgramFiles", "ProgramFiles(x86)"} {
		if d := os.Getenv(v); d != "" {
			m, _ := filepath.Glob(filepath.Join(d, "Image-Line", "FL Studio*", "FL64.exe"))
			l = append(l, m...)
		}
	}
	sort.SliceStable(l, func(i, j int) bool { return flAge(l[i]) > flAge(l[j]) })
	if len(l) == 0 {
		return ""
	}
	return l[0]
}

func flAge(p string) int64 {
	if st, err := os.Stat(p); err == nil {
		return st.ModTime().Unix()
	}
	return 0
}

// FLRunning tells whether FL Studio is open.
func FLRunning() bool {
	c := exec.Command("tasklist", "/FI", "IMAGENAME eq FL64.exe", "/NH")
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	b, err := c.Output()
	return err == nil && strings.Contains(strings.ToLower(string(b)), "fl64.exe")
}

// the switches are written as in FL Studio's manual, which Go's own quoting would change
func flCommand(c *exec.Cmd, exe, dir string) {
	c.Dir = filepath.Dir(exe)
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: `"` + exe + `" /R /Ewav /F"` + dir + `\"`}
}
