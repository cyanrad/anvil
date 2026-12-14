package git

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
)

var slugSanitizer = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

func sanitizeSlug(raw, fallback string) string {
	s := strings.TrimSpace(raw)
	s = strings.ReplaceAll(s, "/", "-")
	s = strings.ReplaceAll(s, "\\", "-")
	s = slugSanitizer.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-._")
	if s == "" {
		return fallback
	}
	if len(s) > 48 {
		s = strings.TrimRight(s[:48], "-._")
	}
	return strings.ToLower(s)
}

// InitRepo initializes a git repository in the project's root folder.
func (s *Service) InitRepo(projectID string) (RepoInfo, error) {
	proj, err := s.resolveProjectFolder(projectID)
	if err != nil {
		return RepoInfo{}, err
	}
	if _, err := runGit(proj.Folder, defaultGitTimeout, "init"); err != nil {
		return RepoInfo{}, err
	}
	invalidateTopLevelCache()
	s.invalidateGitHubCache()
	return s.GetRepoInfo(projectID, "")
}

// GetRepoInfo inspects git repository metadata, branch, upstream ahead/behind, working tree dirtiness, and remotes.
func (s *Service) GetRepoInfo(projectID, workDir string) (RepoInfo, error) {
	proj, targetDir, err := s.resolveWorkDir(projectID, workDir)
	if err != nil {
		return RepoInfo{IsGitRepo: false, WorkDir: targetDir, Error: err.Error()}, nil
	}

	repoRoot := gitTopLevel(targetDir)
	if repoRoot == "" {
		return RepoInfo{
			IsGitRepo:    false,
			MainWorktree: cleanAbsPath(proj.Folder),
			WorkDir:      targetDir,
			Remotes:      []RemoteInfo{},
		}, nil
	}

	// Run worktree list, status --porcelain=v2 --branch, and remote -v in parallel for snappy UI updates.
	var (
		wg         sync.WaitGroup
		wts        []string
		statusOut  string
		remotesOut string
	)
	wg.Add(3)
	go func() {
		defer wg.Done()
		if list, wtErr := listWorktreePaths(targetDir); wtErr == nil {
			wts = list
		}
	}()
	go func() {
		defer wg.Done()
		if res, sErr := runGitReadOnly(targetDir, defaultGitTimeout, "status", "--porcelain=v2", "--branch"); sErr == nil {
			statusOut = res.stdout
		}
	}()
	go func() {
		defer wg.Done()
		if res, rErr := runGitReadOnly(targetDir, defaultGitTimeout, "remote", "-v"); rErr == nil {
			remotesOut = res.stdout
		}
	}()
	wg.Wait()

	mainWT := repoRoot
	if len(wts) > 0 {
		mainWT = wts[0]
	}

	info := RepoInfo{
		IsGitRepo:    true,
		RepoRoot:     repoRoot,
		MainWorktree: mainWT,
		WorkDir:      targetDir,
		IsWorktree:   !samePath(repoRoot, mainWT),
		Remotes:      []RemoteInfo{},
	}

	parsePorcelainV2IntoRepoInfo(statusOut, &info)

	// Fallback branch resolution for freshly initialized repos with no commits yet.
	if info.Branch == "" {
		if res, bErr := runGitReadOnly(targetDir, defaultGitTimeout, "symbolic-ref", "--short", "HEAD"); bErr == nil {
			info.Branch = strings.TrimSpace(res.stdout)
		}
	}
	if info.HeadSHA != "" && len(info.HeadSHA) > 7 && info.HeadSHA != "(initial)" {
		info.HeadSHA = info.HeadSHA[:7]
	}
	if info.HeadSHA == "(initial)" {
		info.HeadSHA = ""
	}
	if info.Detached && info.Branch == "(detached)" && info.HeadSHA != "" {
		info.Branch = info.HeadSHA
	}

	info.Remotes = parseRemotes(remotesOut)
	for _, r := range info.Remotes {
		if r.Name == "origin" {
			info.DefaultRemote = r.Name
			break
		}
	}
	if info.DefaultRemote == "" && len(info.Remotes) > 0 {
		info.DefaultRemote = info.Remotes[0].Name
	}
	// Prefer origin if it's GitHub, otherwise the first GitHub remote.
	for _, r := range info.Remotes {
		if r.IsGitHub {
			if !info.HasGitHubRemote || r.Name == "origin" {
				info.HasGitHubRemote = true
				info.GitHubOwner = r.GitHubOwner
				info.GitHubRepo = r.GitHubRepo
				info.GitHubURL = r.WebURL
			}
		}
	}

	return info, nil
}

func parsePorcelainV2IntoRepoInfo(out string, info *RepoInfo) {
	for _, rawLine := range strings.Split(out, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "# branch.oid ") {
			info.HeadSHA = strings.TrimSpace(strings.TrimPrefix(line, "# branch.oid "))
			continue
		}
		if strings.HasPrefix(line, "# branch.head ") {
			head := strings.TrimSpace(strings.TrimPrefix(line, "# branch.head "))
			if head == "(detached)" {
				info.Detached = true
				info.Branch = "(detached)"
			} else {
				info.Branch = head
			}
			continue
		}
		if strings.HasPrefix(line, "# branch.upstream ") {
			info.Upstream = strings.TrimSpace(strings.TrimPrefix(line, "# branch.upstream "))
			continue
		}
		if strings.HasPrefix(line, "# branch.ab ") {
			parts := strings.Fields(strings.TrimPrefix(line, "# branch.ab "))
			for _, p := range parts {
				if strings.HasPrefix(p, "+") {
					info.Ahead, _ = strconv.Atoi(strings.TrimPrefix(p, "+"))
				} else if strings.HasPrefix(p, "-") {
					info.Behind, _ = strconv.Atoi(strings.TrimPrefix(p, "-"))
				}
			}
			continue
		}
		if strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "? ") {
			info.UntrackedCount++
			info.ChangedCount++
			continue
		}
		if strings.HasPrefix(line, "1 ") || strings.HasPrefix(line, "2 ") || strings.HasPrefix(line, "u ") {
			fields := strings.Fields(line)
			if len(fields) >= 2 && len(fields[1]) == 2 {
				xy := fields[1]
				if xy[0] != '.' {
					info.StagedCount++
				}
				if xy[1] != '.' {
					info.UnstagedCount++
				}
			}
			info.ChangedCount++
		}
	}
	info.Dirty = info.ChangedCount > 0
}

func parseRemotes(out string) []RemoteInfo {
	byName := make(map[string]RemoteInfo)
	order := make([]string, 0)
	for _, rawLine := range strings.Split(out, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		name := fields[0]
		rawURL := fields[1]
		kind := ""
		if len(fields) >= 3 {
			kind = fields[2]
		}
		_, exists := byName[name]
		if !exists {
			order = append(order, name)
		}
		// Prefer push URL or first seen URL.
		if !exists || kind == "(push)" {
			owner, repo, webURL, isGH := ParseGitHubRemoteURL(rawURL)
			byName[name] = RemoteInfo{
				Name:        name,
				URL:         rawURL,
				IsGitHub:    isGH,
				GitHubOwner: owner,
				GitHubRepo:  repo,
				WebURL:      webURL,
			}
		}
	}
	remotes := make([]RemoteInfo, 0, len(order))
	for _, name := range order {
		remotes = append(remotes, byName[name])
	}
	return remotes
}

// ListBranches returns local and remote-tracking branches with ahead/behind counts and active worktree paths.
func (s *Service) ListBranches(projectID, workDir string) ([]BranchInfo, error) {
	_, targetDir, err := s.resolveWorkDir(projectID, workDir)
	if err != nil {
		return nil, err
	}

	const sep = "\x1f"
	format := strings.Join([]string{
		"%(refname)",
		"%(refname:short)",
		"%(HEAD)",
		"%(upstream:short)",
		"%(upstream:track,nobracket)",
		"%(objectname:short)",
		"%(subject)",
		"%(committerdate:relative)",
		"%(worktreepath)",
	}, sep)

	res, err := runGitReadOnly(
		targetDir,
		defaultGitTimeout,
		"for-each-ref",
		"--sort=-committerdate",
		"--format="+format,
		"refs/heads",
		"refs/remotes",
	)
	if err != nil {
		return nil, err
	}

	branches := make([]BranchInfo, 0)
	for _, rawLine := range strings.Split(res.stdout, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.Split(line, sep)
		if len(parts) < 9 {
			continue
		}
		refName := parts[0]
		shortName := parts[1]
		headFlag := strings.TrimSpace(parts[2])
		upstream := strings.TrimSpace(parts[3])
		track := strings.TrimSpace(parts[4])
		sha := strings.TrimSpace(parts[5])
		subject := strings.TrimSpace(parts[6])
		date := strings.TrimSpace(parts[7])
		wtPath := cleanAbsPath(parts[8])

		// Skip symbolic remote HEAD pointers like origin/HEAD.
		if strings.HasSuffix(refName, "/HEAD") {
			continue
		}

		isRemote := strings.HasPrefix(refName, "refs/remotes/")
		remoteName := ""
		if isRemote {
			if idx := strings.Index(shortName, "/"); idx > 0 {
				remoteName = shortName[:idx]
			}
		}

		ahead, behind := parseTrackCounts(track)
		branches = append(branches, BranchInfo{
			Name:          shortName,
			ShortName:     shortName,
			IsCurrent:     headFlag == "*",
			IsRemote:      isRemote,
			Remote:        remoteName,
			Upstream:      upstream,
			Ahead:         ahead,
			Behind:        behind,
			CommitSHA:     sha,
			CommitSubject: subject,
			CommitDate:    date,
			WorktreePath:  wtPath,
		})
	}

	// Put current branch first, then local branches, then remote branches.
	sort.SliceStable(branches, func(i, j int) bool {
		if branches[i].IsCurrent != branches[j].IsCurrent {
			return branches[i].IsCurrent
		}
		if branches[i].IsRemote != branches[j].IsRemote {
			return !branches[i].IsRemote
		}
		return false
	})

	return branches, nil
}

func parseTrackCounts(track string) (ahead, behind int) {
	if track == "" {
		return 0, 0
	}
	for _, chunk := range strings.Split(track, ",") {
		chunk = strings.TrimSpace(chunk)
		if strings.HasPrefix(chunk, "ahead ") {
			ahead, _ = strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(chunk, "ahead ")))
		} else if strings.HasPrefix(chunk, "behind ") {
			behind, _ = strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(chunk, "behind ")))
		}
	}
	return ahead, behind
}

// CreateBranch creates a new local branch from baseRef (defaults to HEAD) and optionally checks it out.
func (s *Service) CreateBranch(projectID, workDir, branchName, baseRef string, checkout bool) error {
	_, targetDir, err := s.resolveWorkDir(projectID, workDir)
	if err != nil {
		return err
	}
	branch := strings.TrimSpace(branchName)
	if branch == "" {
		return errors.New("branch name is required")
	}
	base := strings.TrimSpace(baseRef)
	if checkout {
		args := []string{"checkout", "-b", branch}
		if base != "" {
			args = append(args, base)
		}
		_, err = runGit(targetDir, defaultGitTimeout, args...)
		return err
	}
	args := []string{"branch", branch}
	if base != "" {
		args = append(args, base)
	}
	_, err = runGit(targetDir, defaultGitTimeout, args...)
	return err
}

// DeleteBranch removes a local branch.
func (s *Service) DeleteBranch(projectID, workDir, branchName string, force bool) error {
	_, targetDir, err := s.resolveWorkDir(projectID, workDir)
	if err != nil {
		return err
	}
	branch := strings.TrimSpace(branchName)
	if branch == "" {
		return errors.New("branch name is required")
	}
	flag := "-d"
	if force {
		flag = "-D"
	}
	_, err = runGit(targetDir, defaultGitTimeout, "branch", flag, branch)
	return err
}

func listDirtyFiles(dir string) ([]DirtyFile, error) {
	res, err := runGitReadOnly(dir, defaultGitTimeout, "status", "--porcelain=v1")
	if err != nil {
		return nil, err
	}
	files := make([]DirtyFile, 0)
	for _, rawLine := range strings.Split(res.stdout, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		if len(line) < 4 {
			continue
		}
		xy := line[:2]
		path := strings.TrimSpace(line[3:])
		if idx := strings.Index(path, " -> "); idx >= 0 {
			path = path[idx+4:]
		}
		status := "M"
		switch {
		case xy == "??":
			status = "?"
		case strings.Contains(xy, "U") || xy == "AA" || xy == "DD":
			status = "U"
		case strings.Contains(xy, "A"):
			status = "A"
		case strings.Contains(xy, "D"):
			status = "D"
		case strings.Contains(xy, "R"):
			status = "R"
		}
		files = append(files, DirtyFile{Path: path, Status: status})
	}
	return files, nil
}

// SwitchBranch switches the branch in workDir. If uncommitted files exist and force is false,
// it returns BlockedByDirty=true along with the dirty file list instead of mutating the tree.
func (s *Service) SwitchBranch(projectID, workDir, branchName string, createNew bool, baseRef string, force bool) (SwitchBranchResult, error) {
	_, targetDir, err := s.resolveWorkDir(projectID, workDir)
	if err != nil {
		return SwitchBranchResult{}, err
	}
	branch := strings.TrimSpace(branchName)
	if branch == "" {
		return SwitchBranchResult{}, errors.New("branch name is required")
	}

	// Check if the target branch is already checked out in another worktree.
	if !createNew {
		if wts, wtErr := s.ListWorktrees(projectID); wtErr == nil {
			for _, wt := range wts {
				if wt.Branch == branch && !samePath(wt.Path, targetDir) {
					return SwitchBranchResult{
						Switched:             false,
						Branch:               branch,
						WorkDir:              targetDir,
						ExistingWorktreePath: wt.Path,
						Message:              fmt.Sprintf("Branch %q is already checked out in worktree %s", branch, wt.Name),
					}, nil
				}
			}
		}
	}

	dirtyFiles, err := listDirtyFiles(targetDir)
	if err == nil && len(dirtyFiles) > 0 && !force {
		return SwitchBranchResult{
			Switched:       false,
			Branch:         branch,
			WorkDir:        targetDir,
			BlockedByDirty: true,
			DirtyFiles:     dirtyFiles,
			Message:        fmt.Sprintf("%d uncommitted file(s) would be affected by switching branches", len(dirtyFiles)),
		}, nil
	}

	if err := executeBranchCheckout(targetDir, branch, createNew, baseRef, force); err != nil {
		return SwitchBranchResult{}, err
	}

	// Resolve resulting local branch name (e.g. origin/feat -> feat).
	finalBranch := branch
	if res, bErr := runGitReadOnly(targetDir, defaultGitTimeout, "symbolic-ref", "--short", "HEAD"); bErr == nil {
		if trimmed := strings.TrimSpace(res.stdout); trimmed != "" {
			finalBranch = trimmed
		}
	}

	return SwitchBranchResult{
		Switched: true,
		Branch:   finalBranch,
		WorkDir:  targetDir,
		Message:  fmt.Sprintf("Switched to branch %s", finalBranch),
	}, nil
}

// StashAndSwitchBranch stashes all uncommitted changes (including untracked files) and switches branches.
func (s *Service) StashAndSwitchBranch(projectID, workDir, branchName string, createNew bool, baseRef string) (SwitchBranchResult, error) {
	_, targetDir, err := s.resolveWorkDir(projectID, workDir)
	if err != nil {
		return SwitchBranchResult{}, err
	}
	branch := strings.TrimSpace(branchName)
	if branch == "" {
		return SwitchBranchResult{}, errors.New("branch name is required")
	}

	stashed := false
	dirtyFiles, _ := listDirtyFiles(targetDir)
	if len(dirtyFiles) > 0 {
		msg := fmt.Sprintf("steel: auto-stash before switching to %s", branch)
		if _, err := runGit(targetDir, defaultGitTimeout, "stash", "push", "-u", "-m", msg); err != nil {
			return SwitchBranchResult{}, fmt.Errorf("stash changes: %w", err)
		}
		stashed = true
	}

	if err := executeBranchCheckout(targetDir, branch, createNew, baseRef, false); err != nil {
		return SwitchBranchResult{}, err
	}

	finalBranch := branch
	if res, bErr := runGitReadOnly(targetDir, defaultGitTimeout, "symbolic-ref", "--short", "HEAD"); bErr == nil {
		if trimmed := strings.TrimSpace(res.stdout); trimmed != "" {
			finalBranch = trimmed
		}
	}

	return SwitchBranchResult{
		Switched: true,
		Branch:   finalBranch,
		WorkDir:  targetDir,
		Stashed:  stashed,
		Message:  fmt.Sprintf("Stashed changes and switched to %s", finalBranch),
	}, nil
}

func executeBranchCheckout(targetDir, branch string, createNew bool, baseRef string, force bool) error {
	if createNew {
		args := []string{"checkout"}
		if force {
			args = append(args, "-f")
		}
		args = append(args, "-b", branch)
		if base := strings.TrimSpace(baseRef); base != "" {
			args = append(args, base)
		}
		_, err := runGit(targetDir, defaultGitTimeout, args...)
		return err
	}

	// If switching to a remote-tracking branch like origin/foo, check if a local branch exists or create tracking branch.
	if _, err := runGitReadOnly(targetDir, defaultGitTimeout, "show-ref", "--verify", "--quiet", "refs/remotes/"+branch); err == nil {
		if idx := strings.Index(branch, "/"); idx > 0 {
			localName := branch[idx+1:]
			// If local branch doesn't exist yet, create tracking branch.
			if _, localErr := runGitReadOnly(targetDir, defaultGitTimeout, "show-ref", "--verify", "--quiet", "refs/heads/"+localName); localErr != nil {
				args := []string{"checkout"}
				if force {
					args = append(args, "-f")
				}
				args = append(args, "-b", localName, "--track", branch)
				_, err := runGit(targetDir, defaultGitTimeout, args...)
				return err
			}
			branch = localName
		}
	}

	args := []string{"checkout"}
	if force {
		args = append(args, "-f")
	}
	args = append(args, branch)
	_, err := runGit(targetDir, defaultGitTimeout, args...)
	return err
}

// ListWorktrees lists all git worktrees for a project with concurrent non-locking dirty status checks.
func (s *Service) ListWorktrees(projectID string) ([]WorktreeInfo, error) {
	proj, err := s.resolveProjectFolder(projectID)
	if err != nil {
		return nil, err
	}
	res, err := runGitReadOnly(proj.Folder, defaultGitTimeout, "worktree", "list", "--porcelain")
	if err != nil {
		return []WorktreeInfo{}, nil
	}

	worktrees := parseWorktreesPorcelain(res.stdout)

	// Populate dirty counts concurrently without acquiring any git index locks.
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for i := range worktrees {
		if worktrees[i].Prunable {
			continue
		}
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if files, fErr := listDirtyFiles(worktrees[idx].Path); fErr == nil {
				worktrees[idx].ChangedCount = len(files)
				worktrees[idx].Dirty = len(files) > 0
			}
		}(i)
	}
	wg.Wait()

	return worktrees, nil
}

func parseWorktreesPorcelain(out string) []WorktreeInfo {
	var (
		list    []WorktreeInfo
		current *WorktreeInfo
	)
	flush := func() {
		if current != nil && current.Path != "" {
			if len(current.HeadSHA) > 7 {
				current.HeadSHA = current.HeadSHA[:7]
			}
			current.Name = filepath.Base(current.Path)
			current.IsMain = len(list) == 0
			if current.Detached && current.Branch == "" {
				current.Branch = current.HeadSHA
			}
			list = append(list, *current)
		}
		current = nil
	}

	for _, rawLine := range strings.Split(out, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		if strings.TrimSpace(line) == "" {
			flush()
			continue
		}
		switch {
		case strings.HasPrefix(line, "worktree "):
			flush()
			p := cleanAbsPath(strings.TrimSpace(strings.TrimPrefix(line, "worktree ")))
			current = &WorktreeInfo{Path: p}
		case current == nil:
			continue
		case strings.HasPrefix(line, "HEAD "):
			current.HeadSHA = strings.TrimSpace(strings.TrimPrefix(line, "HEAD "))
		case strings.HasPrefix(line, "branch "):
			ref := strings.TrimSpace(strings.TrimPrefix(line, "branch "))
			current.Branch = strings.TrimPrefix(ref, "refs/heads/")
		case line == "detached":
			current.Detached = true
		case strings.HasPrefix(line, "locked"):
			current.Locked = true
		case strings.HasPrefix(line, "prunable"):
			current.Prunable = true
		}
	}
	flush()
	if list == nil {
		return []WorktreeInfo{}
	}
	return list
}

// CreateWorktree creates a new git worktree in an isolated directory under ~/.steel/worktrees
// (or input.CustomPath) without holding any global application lock.
func (s *Service) CreateWorktree(projectID string, input CreateWorktreeInput) (WorktreeInfo, error) {
	proj, err := s.resolveProjectFolder(projectID)
	if err != nil {
		return WorktreeInfo{}, err
	}
	branch := strings.TrimSpace(input.BranchName)
	if branch == "" {
		return WorktreeInfo{}, errors.New("branch name is required")
	}

	targetPath := strings.TrimSpace(input.CustomPath)
	if targetPath == "" {
		baseRoot := filepath.Join(s.store.DataDir(), "worktrees")
		if s.store.DataDir() == "" {
			baseRoot = filepath.Join(filepath.Dir(cleanAbsPath(proj.Folder)), ".steel-worktrees")
		}
		projShort := proj.ID
		if len(projShort) > 8 {
			projShort = projShort[:8]
		}
		projDir := fmt.Sprintf("%s-%s", sanitizeSlug(proj.Name, "project"), projShort)
		wtSlug := sanitizeSlug(branch, "worktree")
		candidate := filepath.Join(baseRoot, projDir, wtSlug)
		// Avoid collisions with any existing folder on disk.
		for suffix := 2; suffix < 100; suffix++ {
			if _, statErr := os.Stat(candidate); os.IsNotExist(statErr) {
				break
			}
			candidate = filepath.Join(baseRoot, projDir, fmt.Sprintf("%s-%d", wtSlug, suffix))
		}
		targetPath = candidate
	}
	targetPath = cleanAbsPath(targetPath)
	if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
		return WorktreeInfo{}, fmt.Errorf("prepare worktree parent dir: %w", err)
	}

	args := []string{"worktree", "add"}
	if input.CreateNewBranch {
		args = append(args, "-b", branch, targetPath)
		if base := strings.TrimSpace(input.BaseRef); base != "" {
			args = append(args, base)
		}
	} else {
		// If branch is a remote ref (e.g. origin/feat), create a local tracking branch in the worktree.
		if _, rErr := runGitReadOnly(proj.Folder, defaultGitTimeout, "show-ref", "--verify", "--quiet", "refs/remotes/"+branch); rErr == nil {
			if idx := strings.Index(branch, "/"); idx > 0 {
				localName := branch[idx+1:]
				if _, lErr := runGitReadOnly(proj.Folder, defaultGitTimeout, "show-ref", "--verify", "--quiet", "refs/heads/"+localName); lErr != nil {
					args = append(args, "-b", localName, "--track", targetPath, branch)
				} else {
					args = append(args, targetPath, localName)
				}
			} else {
				args = append(args, targetPath, branch)
			}
		} else {
			args = append(args, targetPath, branch)
		}
	}

	if _, err := runGit(proj.Folder, worktreeGitTimeout, args...); err != nil {
		return WorktreeInfo{}, err
	}

	wts, err := s.ListWorktrees(projectID)
	if err == nil {
		for _, wt := range wts {
			if samePath(wt.Path, targetPath) {
				return wt, nil
			}
		}
	}
	return WorktreeInfo{
		Path:   targetPath,
		Name:   filepath.Base(targetPath),
		Branch: branch,
		IsMain: false,
	}, nil
}

// RemoveWorktree removes a non-main git worktree and prunes stale worktree metadata.
func (s *Service) RemoveWorktree(projectID, worktreePath string, force bool) error {
	proj, err := s.resolveProjectFolder(projectID)
	if err != nil {
		return err
	}
	target := cleanAbsPath(worktreePath)
	if target == "" {
		return errors.New("worktree path is required")
	}
	mainRoot := gitTopLevel(proj.Folder)
	if samePath(target, proj.Folder) || (mainRoot != "" && samePath(target, mainRoot)) {
		return errors.New("cannot remove the main project worktree")
	}
	args := []string{"worktree", "remove"}
	if force {
		args = append(args, "--force")
	}
	args = append(args, target)
	if _, err := runGit(proj.Folder, worktreeGitTimeout, args...); err != nil {
		return err
	}
	_, _ = runGit(proj.Folder, defaultGitTimeout, "worktree", "prune")
	invalidateTopLevelCache()
	return nil
}

// PruneWorktrees cleans up stale worktree administrative files.
func (s *Service) PruneWorktrees(projectID string) error {
	proj, err := s.resolveProjectFolder(projectID)
	if err != nil {
		return err
	}
	_, err = runGit(proj.Folder, defaultGitTimeout, "worktree", "prune")
	return err
}

// AddRemote configures a new remote (e.g. origin) on the repository.
func (s *Service) AddRemote(projectID, workDir, name, rawURL string) error {
	_, targetDir, err := s.resolveWorkDir(projectID, workDir)
	if err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	rawURL = strings.TrimSpace(rawURL)
	if name == "" {
		name = "origin"
	}
	if rawURL == "" {
		return errors.New("remote URL is required")
	}
	// If the remote already exists, update its URL instead of failing.
	if _, checkErr := runGitReadOnly(targetDir, defaultGitTimeout, "remote", "get-url", name); checkErr == nil {
		_, err = runGit(targetDir, defaultGitTimeout, "remote", "set-url", name, rawURL)
		if err == nil {
			s.invalidateGitHubCache()
		}
		return err
	}
	_, err = runGit(targetDir, defaultGitTimeout, "remote", "add", name, rawURL)
	if err == nil {
		s.invalidateGitHubCache()
	}
	return err
}

// Fetch fetches updates from the specified remote (or --all --prune when empty).
func (s *Service) Fetch(projectID, workDir, remote string) (GitOpResult, error) {
	_, targetDir, err := s.resolveWorkDir(projectID, workDir)
	if err != nil {
		return GitOpResult{}, err
	}
	args := []string{"fetch", "--prune"}
	if r := strings.TrimSpace(remote); r != "" {
		args = append(args, r)
	} else {
		args = append(args, "--all")
	}
	res, err := runGit(targetDir, networkGitTimeout, args...)
	out := strings.TrimSpace(res.stdout + "\n" + res.stderr)
	if err != nil {
		return GitOpResult{Success: false, Summary: "Fetch failed", Output: out}, err
	}
	return GitOpResult{Success: true, Summary: "Fetched remote refs", Output: out}, nil
}

// Pull pulls changes into the active branch in workDir.
func (s *Service) Pull(projectID, workDir, remote, branch string) (GitOpResult, error) {
	_, targetDir, err := s.resolveWorkDir(projectID, workDir)
	if err != nil {
		return GitOpResult{}, err
	}
	args := []string{"pull"}
	if r := strings.TrimSpace(remote); r != "" {
		args = append(args, r)
		if b := strings.TrimSpace(branch); b != "" {
			args = append(args, b)
		}
	}
	res, err := runGit(targetDir, networkGitTimeout, args...)
	out := strings.TrimSpace(res.stdout + "\n" + res.stderr)
	if err != nil {
		return GitOpResult{Success: false, Summary: "Pull failed", Output: out}, err
	}
	return GitOpResult{Success: true, Summary: "Pulled latest changes", Output: out}, nil
}

// Push pushes the current or specified branch to a remote, optionally setting upstream or using --force-with-lease.
func (s *Service) Push(projectID, workDir, remote, branch string, setUpstream, forceWithLease bool) (GitOpResult, error) {
	_, targetDir, err := s.resolveWorkDir(projectID, workDir)
	if err != nil {
		return GitOpResult{}, err
	}
	r := strings.TrimSpace(remote)
	b := strings.TrimSpace(branch)
	if r == "" {
		r = "origin"
	}
	if b == "" {
		if res, bErr := runGitReadOnly(targetDir, defaultGitTimeout, "symbolic-ref", "--short", "HEAD"); bErr == nil {
			b = strings.TrimSpace(res.stdout)
		}
	}
	// Automatically enable -u if the branch has no upstream configured yet.
	if !setUpstream && b != "" {
		if _, upErr := runGitReadOnly(targetDir, defaultGitTimeout, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}"); upErr != nil {
			setUpstream = true
		}
	}

	args := []string{"push"}
	if setUpstream {
		args = append(args, "-u")
	}
	if forceWithLease {
		args = append(args, "--force-with-lease")
	}
	args = append(args, r)
	if b != "" {
		args = append(args, b)
	}

	res, err := runGit(targetDir, networkGitTimeout, args...)
	out := strings.TrimSpace(res.stdout + "\n" + res.stderr)
	if err != nil {
		return GitOpResult{Success: false, Summary: "Push failed", Output: out}, err
	}
	summary := fmt.Sprintf("Pushed %s to %s", b, r)
	if b == "" {
		summary = fmt.Sprintf("Pushed to %s", r)
	}
	return GitOpResult{Success: true, Summary: summary, Output: out}, nil
}
