package agent

import (
	"os/exec"
	"strconv"
	"syscall"
)

// exeSuffix is appended to bare CLI names when probing well-known install locations.
const exeSuffix = ".exe"

// createNoWindow prevents Windows from allocating a console window (which steals focus in GlazeWM).
const createNoWindow = 0x08000000

// configureChildProcess suppresses console allocation and window flash when launched from the Windows GUI binary.
func configureChildProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
}

// killProcessTree terminates a CLI process and any child processes so inherited stdout pipes close immediately.
func killProcessTree(pid int) {
	if pid <= 0 {
		return
	}
	kill := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid))
	configureChildProcess(kill)
	_ = kill.Run()
}
