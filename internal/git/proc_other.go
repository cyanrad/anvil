//go:build !windows

package git

import "os/exec"

// hideConsoleWindow is a no-op off Windows, where GUI apps never allocate console windows for children.
func hideConsoleWindow(cmd *exec.Cmd) {}
