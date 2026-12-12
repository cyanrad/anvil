package store

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
)

// openFolderCmdFn builds the OS command used to open a local directory; overridable in tests.
var openFolderCmdFn = defaultOpenFolderCmd

func defaultOpenFolderCmd(dir string) *exec.Cmd {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("explorer.exe", dir)
	case "darwin":
		return exec.Command("open", dir)
	default:
		return exec.Command("xdg-open", dir)
	}
}

// OpenProjectFolder opens the project's local directory in the OS file manager.
func (s *Store) OpenProjectFolder(id string) error {
	p, err := s.GetProject(id)
	if err != nil {
		return err
	}
	info, err := os.Stat(p.Folder)
	if err != nil {
		return fmt.Errorf("project folder unavailable: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("%w: project path is not a directory", ErrInvalidInput)
	}
	cmd := openFolderCmdFn(p.Folder)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("open project folder: %w", err)
	}
	return nil
}
