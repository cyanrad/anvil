package shellenv

import (
	"context"
	"os"
	"os/exec"
	"time"
)

// ImportLoginPath prepends the user's login-shell PATH to the process PATH.
// Apps launched from Finder or the Dock inherit launchd's minimal PATH (/usr/bin:/bin:/usr/sbin:/sbin),
// which hides CLIs installed via Homebrew, npm, or ~/.local/bin (claude, codex, gh, git, node).
func ImportLoginPath() {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/zsh"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// -i and -l together source both profile and rc files, where version managers usually extend PATH.
	cmd := exec.CommandContext(ctx, shell, "-ilc", `printf '%s%s%s' "`+pathMarker+`" "$PATH" "`+pathMarker+`"`)
	cmd.Env = append(os.Environ(), "DISABLE_AUTO_UPDATE=true")
	out, err := cmd.Output()
	if err != nil {
		return
	}
	loginPath, ok := extractMarkedValue(string(out))
	if !ok || loginPath == "" {
		return
	}
	_ = os.Setenv("PATH", mergePathLists(loginPath, os.Getenv("PATH")))
}
