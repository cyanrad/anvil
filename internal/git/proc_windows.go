package git

import (
	"os/exec"
	"syscall"
)

// createNoWindow prevents Windows from allocating a console window (which steals focus).
const createNoWindow = 0x08000000

// hideConsoleWindow stops git/gh children of the GUI binary from flashing a console window.
func hideConsoleWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
}
