package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"steel/internal/store"
)

const (
	// createNoWindow prevents Windows from allocating a console window (which steals focus).
	createNoWindow = 0x08000000

	defaultGitTimeout    = 20 * time.Second
	worktreeGitTimeout   = 90 * time.Second
	networkGitTimeout    = 60 * time.Second
	defaultGHTimeout     = 30 * time.Second
	maxDiffOutputBytes   = 2 * 1024 * 1024
	maxFileViewBytes     = 512 * 1024
	topLevelCacheTTL     = 30 * time.Second
	ghStatusCacheTTL     = 60 * time.Second
)

type cachedTopLevel struct {
	root      string
	expiresAt time.Time
}

type cachedGHStatus struct {
	status    GitHubStatus
	expiresAt time.Time
}

var (
	topLevelMu    sync.Mutex
	topLevelCache = make(map[string]cachedTopLevel)
)

// Service provides local git, worktree, viewer, and GitHub operations exposed as a Wails service.
// It deliberately holds no global lock across git/gh subprocesses so worktree operations and
// background queries never lock the UI or other threads.
type Service struct {
	store     *store.Store
	ghCacheMu sync.Mutex
	ghCache   map[string]cachedGHStatus
}

// NewService constructs a Git & GitHub Wails service backed by the Steel store.
func NewService(st *store.Store) *Service {
	return &Service{
		store:   st,
		ghCache: make(map[string]cachedGHStatus),
	}
}

func (s *Service) invalidateGitHubCache() {
	s.ghCacheMu.Lock()
	clear(s.ghCache)
	s.ghCacheMu.Unlock()
}

func invalidateTopLevelCache() {
	topLevelMu.Lock()
	clear(topLevelCache)
	topLevelMu.Unlock()
}

type cmdResult struct {
	stdout   string
	stderr   string
	exitCode int
}

func runCommand(ctx context.Context, timeout time.Duration, dir, bin string, extraEnv []string, args ...string) (cmdResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, bin, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	env := os.Environ()
	// Prevent git/gh from ever blocking on interactive terminal prompts.
	env = append(env,
		"GIT_TERMINAL_PROMPT=0",
		"GCM_INTERACTIVE=never",
		"GH_PROMPT_DISABLED=1",
		"NO_COLOR=1",
	)
	if len(extraEnv) > 0 {
		env = append(env, extraEnv...)
	}
	cmd.Env = env
	if runtime.GOOS == "windows" {
		cmd.SysProcAttr = &syscall.SysProcAttr{
			HideWindow:    true,
			CreationFlags: createNoWindow,
		}
	}

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	res := cmdResult{
		stdout: stdout.String(),
		stderr: stderr.String(),
	}
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			res.exitCode = exitErr.ExitCode()
		} else {
			res.exitCode = -1
		}
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			return res, fmt.Errorf("%s timed out after %s", bin, timeout)
		}
		msg := strings.TrimSpace(res.stderr)
		if msg == "" {
			msg = strings.TrimSpace(res.stdout)
		}
		if msg == "" {
			msg = err.Error()
		}
		return res, errors.New(msg)
	}
	return res, nil
}

func runGit(dir string, timeout time.Duration, args ...string) (cmdResult, error) {
	if timeout <= 0 {
		timeout = defaultGitTimeout
	}
	// Disable optional locks on read-oriented commands? Caller passes --no-optional-locks when appropriate.
	return runCommand(context.Background(), timeout, dir, "git", nil, args...)
}

func runGitReadOnly(dir string, timeout time.Duration, args ...string) (cmdResult, error) {
	if timeout <= 0 {
		timeout = defaultGitTimeout
	}
	// --no-optional-locks ensures status/diff/log reads never contend on .git/index.lock!
	full := append([]string{"--no-optional-locks"}, args...)
	return runCommand(context.Background(), timeout, dir, "git", nil, full...)
}

func runGH(dir string, timeout time.Duration, args ...string) (cmdResult, error) {
	if timeout <= 0 {
		timeout = defaultGHTimeout
	}
	return runCommand(context.Background(), timeout, dir, "gh", nil, args...)
}

func cleanAbsPath(p string) string {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return ""
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return filepath.Clean(trimmed)
	}
	cleaned := filepath.Clean(abs)
	if resolved, err := filepath.EvalSymlinks(cleaned); err == nil && resolved != "" {
		return filepath.Clean(resolved)
	}
	return cleaned
}

func samePath(a, b string) bool {
	ca := cleanAbsPath(a)
	cb := cleanAbsPath(b)
	if ca == "" || cb == "" {
		return false
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}

// resolveProjectFolder looks up the project's canonical main folder.
func (s *Service) resolveProjectFolder(projectID string) (store.Project, error) {
	if s.store == nil {
		return store.Project{}, errors.New("store is not initialized")
	}
	proj, err := s.store.GetProject(strings.TrimSpace(projectID))
	if err != nil {
		return store.Project{}, err
	}
	return proj, nil
}

func gitTopLevel(dir string) string {
	key := strings.ToLower(cleanAbsPath(dir))
	if key != "" {
		now := time.Now()
		topLevelMu.Lock()
		if entry, ok := topLevelCache[key]; ok && now.Before(entry.expiresAt) {
			topLevelMu.Unlock()
			return entry.root
		}
		topLevelMu.Unlock()
	}

	res, err := runGitReadOnly(dir, defaultGitTimeout, "rev-parse", "--show-toplevel")
	if err != nil {
		return ""
	}
	top := strings.TrimSpace(res.stdout)
	if top == "" {
		return ""
	}
	cleaned := cleanAbsPath(top)
	if key != "" && cleaned != "" {
		topLevelMu.Lock()
		topLevelCache[key] = cachedTopLevel{root: cleaned, expiresAt: time.Now().Add(topLevelCacheTTL)}
		topLevelMu.Unlock()
	}
	return cleaned
}

// resolveWorkDir validates workDir for projectID, defaulting to the project's git worktree root
// (or the project folder itself when not inside a git repository).
// When workDir is provided, it must either match the project folder/worktree root or be a registered
// git worktree belonging to the same repository.
func (s *Service) resolveWorkDir(projectID, workDir string) (store.Project, string, error) {
	proj, err := s.resolveProjectFolder(projectID)
	if err != nil {
		return store.Project{}, "", err
	}
	mainDir := cleanAbsPath(proj.Folder)
	mainRoot := gitTopLevel(mainDir)
	effectiveMain := mainDir
	if mainRoot != "" {
		effectiveMain = mainRoot
	}

	trimmed := strings.TrimSpace(workDir)
	if trimmed == "" || samePath(trimmed, mainDir) || (mainRoot != "" && samePath(trimmed, mainRoot)) {
		return proj, effectiveMain, nil
	}

	target := cleanAbsPath(trimmed)
	if info, err := os.Stat(target); err != nil || !info.IsDir() {
		return proj, effectiveMain, fmt.Errorf("worktree directory does not exist: %s", target)
	}
	targetRoot := gitTopLevel(target)
	if targetRoot == "" {
		targetRoot = target
	}

	// Verify target is a registered worktree of this repository.
	wts, err := listWorktreePaths(effectiveMain)
	if err == nil {
		for _, wt := range wts {
			if samePath(wt, targetRoot) || samePath(wt, target) {
				return proj, wt, nil
			}
		}
	}
	return proj, effectiveMain, fmt.Errorf("directory %s is not a worktree of project %s", target, proj.Name)
}

func listWorktreePaths(repoDir string) ([]string, error) {
	res, err := runGitReadOnly(repoDir, defaultGitTimeout, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	var out []string
	for _, line := range strings.Split(res.stdout, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "worktree ") {
			p := strings.TrimSpace(strings.TrimPrefix(line, "worktree "))
			if p != "" {
				out = append(out, cleanAbsPath(p))
			}
		}
	}
	return out, nil
}

var (
	ghHTTPSRegex = regexp.MustCompile(`^https?://(?:[^@/]+@)?github\.com[:/]([^/]+)/([^/]+?)(?:\.git)?/?$`)
	ghSSHRegex   = regexp.MustCompile(`^(?:ssh://)?git@github\.com[:/]([^/]+)/([^/]+?)(?:\.git)?/?$`)
)

// ParseGitHubRemoteURL extracts (owner, repo, webURL, ok) from common GitHub HTTPS/SSH remote URLs.
func ParseGitHubRemoteURL(raw string) (owner, repo, webURL string, ok bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", "", "", false
	}
	if m := ghHTTPSRegex.FindStringSubmatch(trimmed); len(m) == 3 {
		return m[1], m[2], fmt.Sprintf("https://github.com/%s/%s", m[1], m[2]), true
	}
	if m := ghSSHRegex.FindStringSubmatch(trimmed); len(m) == 3 {
		return m[1], m[2], fmt.Sprintf("https://github.com/%s/%s", m[1], m[2]), true
	}
	return "", "", "", false
}

// OpenExternalURL opens a safe http/https URL in the system default browser.
func (s *Service) OpenExternalURL(rawURL string) error {
	trimmed := strings.TrimSpace(rawURL)
	parsed, err := url.Parse(trimmed)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return fmt.Errorf("invalid URL: %q", rawURL)
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", parsed.String())
		cmd.SysProcAttr = &syscall.SysProcAttr{
			HideWindow:    true,
			CreationFlags: createNoWindow,
		}
	case "darwin":
		cmd = exec.Command("open", parsed.String())
	default:
		cmd = exec.Command("xdg-open", parsed.String())
	}
	return cmd.Start()
}

// OpenWorktreeFolder opens a project's main folder or worktree directory in the OS file explorer.
func (s *Service) OpenWorktreeFolder(projectID, workDir string) error {
	_, targetDir, err := s.resolveWorkDir(projectID, workDir)
	if err != nil {
		return err
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("explorer.exe", targetDir)
	case "darwin":
		cmd = exec.Command("open", targetDir)
	default:
		cmd = exec.Command("xdg-open", targetDir)
	}
	return cmd.Start()
}
