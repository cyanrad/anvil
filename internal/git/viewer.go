package git

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"steel/internal/tabular"
)

// GetStatus returns the working tree's staged, unstaged, untracked, and conflicted files with line stats.
func (s *Service) GetStatus(projectID, workDir string) (WorkingTreeStatus, error) {
	_, targetDir, err := s.resolveWorkDir(projectID, workDir)
	if err != nil {
		return WorkingTreeStatus{}, err
	}

	st := WorkingTreeStatus{
		Files: make([]FileChange, 0),
	}

	// Run status and both numstat diffs concurrently instead of serially.
	var (
		res   cmdResult
		stErr error
	)
	stagedStats := make(map[string]statPair)
	unstagedStats := make(map[string]statPair)
	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		res, stErr = runGitReadOnly(targetDir, defaultGitTimeout, "status", "--porcelain=v1", "-b")
	}()
	go func() {
		defer wg.Done()
		if r, e := runGitReadOnly(targetDir, defaultGitTimeout, "diff", "--cached", "--numstat"); e == nil {
			parseNumstat(r.stdout, stagedStats)
		}
	}()
	go func() {
		defer wg.Done()
		if r, e := runGitReadOnly(targetDir, defaultGitTimeout, "diff", "--numstat"); e == nil {
			parseNumstat(r.stdout, unstagedStats)
		}
	}()
	wg.Wait()

	if stErr != nil {
		return WorkingTreeStatus{}, stErr
	}

	for _, rawLine := range strings.Split(res.stdout, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "## ") {
			parseShortBranchHeader(strings.TrimPrefix(line, "## "), &st)
			continue
		}
		if len(line) < 4 {
			continue
		}
		x := line[0:1]
		y := line[1:2]
		pathPart := line[3:]
		oldPath := ""
		path := unquoteGitPath(pathPart)
		if idx := strings.Index(pathPart, " -> "); idx >= 0 {
			oldPath = unquoteGitPath(pathPart[:idx])
			path = unquoteGitPath(pathPart[idx+4:])
		}

		untracked := x == "?" && y == "?"
		conflicted := x == "U" || y == "U" || (x == "A" && y == "A") || (x == "D" && y == "D")
		staged := !untracked && x != " " && x != "?"
		unstaged := !untracked && y != " " && y != "?"

		status := "M"
		switch {
		case untracked:
			status = "?"
		case conflicted:
			status = "U"
		case x == "A" || y == "A":
			status = "A"
		case x == "D" || y == "D":
			status = "D"
		case x == "R" || y == "R":
			status = "R"
		case x == "C" || y == "C":
			status = "C"
		}

		add := stagedStats[path].add + unstagedStats[path].add
		del := stagedStats[path].del + unstagedStats[path].del

		st.Files = append(st.Files, FileChange{
			Path:           path,
			OldPath:        oldPath,
			IndexStatus:    strings.TrimSpace(x),
			WorkTreeStatus: strings.TrimSpace(y),
			Status:         status,
			Staged:         staged,
			Unstaged:       unstaged,
			Untracked:      untracked,
			Conflicted:     conflicted,
			Additions:      add,
			Deletions:      del,
		})
	}

	return st, nil
}

func parseShortBranchHeader(hdr string, st *WorkingTreeStatus) {
	if strings.HasPrefix(hdr, "No commits yet on ") {
		st.Branch = strings.TrimPrefix(hdr, "No commits yet on ")
		return
	}
	if strings.HasPrefix(hdr, "HEAD (no branch)") {
		st.Branch = "HEAD"
		return
	}
	branchPart := hdr
	if idx := strings.Index(hdr, " ["); idx >= 0 {
		bracket := strings.TrimSuffix(hdr[idx+2:], "]")
		st.Ahead, st.Behind = parseTrackCounts(bracket)
		branchPart = hdr[:idx]
	}
	if idx := strings.Index(branchPart, "..."); idx >= 0 {
		st.Branch = branchPart[:idx]
		st.Upstream = branchPart[idx+3:]
	} else {
		st.Branch = branchPart
	}
}

type statPair struct {
	add int
	del int
}

func parseNumstat(out string, dst map[string]statPair) {
	for _, rawLine := range strings.Split(out, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) != 3 {
			continue
		}
		add, _ := strconv.Atoi(parts[0])
		del, _ := strconv.Atoi(parts[1])
		p := parts[2]
		if idx := strings.Index(p, " => "); idx >= 0 {
			// Handle rename numstat like "a/{old => new}/b" or "old => new".
			p = resolveRenamePath(p)
		}
		prev := dst[p]
		dst[p] = statPair{add: prev.add + add, del: prev.del + del}
	}
}

func resolveRenamePath(raw string) string {
	if open := strings.Index(raw, "{"); open >= 0 {
		if closeIdx := strings.Index(raw[open:], "}"); closeIdx >= 0 {
			inner := raw[open+1 : open+closeIdx]
			if arrow := strings.Index(inner, " => "); arrow >= 0 {
				after := inner[arrow+4:]
				return strings.ReplaceAll(raw[:open]+after+raw[open+closeIdx+1:], "//", "/")
			}
		}
	}
	if arrow := strings.Index(raw, " => "); arrow >= 0 {
		return raw[arrow+4:]
	}
	return raw
}

func unquoteGitPath(p string) string {
	trimmed := strings.TrimSpace(p)
	if len(trimmed) >= 2 && trimmed[0] == '"' && trimmed[len(trimmed)-1] == '"' {
		if unq, err := strconv.Unquote(trimmed); err == nil {
			return unq
		}
	}
	return trimmed
}

// StageFiles stages specific paths, or all changes when paths is empty.
func (s *Service) StageFiles(projectID, workDir string, paths []string) error {
	_, targetDir, err := s.resolveWorkDir(projectID, workDir)
	if err != nil {
		return err
	}
	if len(paths) == 0 {
		_, err = runGit(targetDir, defaultGitTimeout, "add", "-A")
		return err
	}
	args := append([]string{"add", "--"}, paths...)
	_, err = runGit(targetDir, defaultGitTimeout, args...)
	return err
}

// UnstageFiles unstages specific paths, or all staged files when paths is empty.
func (s *Service) UnstageFiles(projectID, workDir string, paths []string) error {
	_, targetDir, err := s.resolveWorkDir(projectID, workDir)
	if err != nil {
		return err
	}
	// Check if repo has HEAD yet; on an unborn branch use git rm --cached.
	_, headErr := runGitReadOnly(targetDir, defaultGitTimeout, "rev-parse", "--verify", "HEAD")
	if headErr != nil {
		if len(paths) == 0 {
			_, err = runGit(targetDir, defaultGitTimeout, "rm", "--cached", "-r", "--quiet", ".")
			return err
		}
		args := append([]string{"rm", "--cached", "--quiet", "--"}, paths...)
		_, err = runGit(targetDir, defaultGitTimeout, args...)
		return err
	}

	if len(paths) == 0 {
		_, err = runGit(targetDir, defaultGitTimeout, "reset", "HEAD")
		return err
	}
	args := append([]string{"reset", "HEAD", "--"}, paths...)
	_, err = runGit(targetDir, defaultGitTimeout, args...)
	return err
}

// DiscardFile discards unstaged changes for a tracked file or deletes an untracked file.
func (s *Service) DiscardFile(projectID, workDir, filePath string, untracked bool) error {
	_, targetDir, err := s.resolveWorkDir(projectID, workDir)
	if err != nil {
		return err
	}
	clean := strings.TrimSpace(filePath)
	if clean == "" {
		return errors.New("file path is required")
	}
	if untracked {
		abs := cleanAbsPath(filepath.Join(targetDir, filepath.FromSlash(clean)))
		if !strings.HasPrefix(strings.ToLower(abs), strings.ToLower(cleanAbsPath(targetDir))) {
			return errors.New("path escapes repository")
		}
		return os.RemoveAll(abs)
	}
	_, err = runGit(targetDir, defaultGitTimeout, "checkout", "--", clean)
	return err
}

// Commit creates a git commit from staged changes.
func (s *Service) Commit(projectID, workDir, message string, amend bool) (GitOpResult, error) {
	_, targetDir, err := s.resolveWorkDir(projectID, workDir)
	if err != nil {
		return GitOpResult{}, err
	}
	msg := strings.TrimSpace(message)
	if msg == "" && !amend {
		return GitOpResult{}, errors.New("commit message is required")
	}
	args := []string{"commit"}
	if amend {
		args = append(args, "--amend")
		if msg == "" {
			args = append(args, "--no-edit")
		} else {
			args = append(args, "-m", msg)
		}
	} else {
		args = append(args, "-m", msg)
	}
	res, err := runGit(targetDir, defaultGitTimeout, args...)
	out := strings.TrimSpace(res.stdout + "\n" + res.stderr)
	if err != nil {
		return GitOpResult{Success: false, Summary: "Commit failed", Output: out}, err
	}
	return GitOpResult{Success: true, Summary: "Committed changes", Output: out}, nil
}

// ListStashes lists all saved git stashes.
func (s *Service) ListStashes(projectID, workDir string) ([]StashEntry, error) {
	_, targetDir, err := s.resolveWorkDir(projectID, workDir)
	if err != nil {
		return nil, err
	}
	const sep = "\x1f"
	res, err := runGitReadOnly(targetDir, defaultGitTimeout, "stash", "list", "--format=%gd"+sep+"%gs"+sep+"%cr")
	if err != nil {
		return []StashEntry{}, nil
	}
	entries := make([]StashEntry, 0)
	for _, rawLine := range strings.Split(res.stdout, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		if line == "" {
			continue
		}
		parts := strings.Split(line, sep)
		if len(parts) < 3 {
			continue
		}
		entries = append(entries, StashEntry{
			Ref:     parts[0],
			Message: parts[1],
			Date:    parts[2],
		})
	}
	return entries, nil
}

// StashSave saves working tree changes to the stash stack.
func (s *Service) StashSave(projectID, workDir, message string, includeUntracked bool) (GitOpResult, error) {
	_, targetDir, err := s.resolveWorkDir(projectID, workDir)
	if err != nil {
		return GitOpResult{}, err
	}
	args := []string{"stash", "push"}
	if includeUntracked {
		args = append(args, "-u")
	}
	if m := strings.TrimSpace(message); m != "" {
		args = append(args, "-m", m)
	}
	res, err := runGit(targetDir, defaultGitTimeout, args...)
	out := strings.TrimSpace(res.stdout + "\n" + res.stderr)
	if err != nil {
		return GitOpResult{Success: false, Summary: "Stash failed", Output: out}, err
	}
	return GitOpResult{Success: true, Summary: "Stashed changes", Output: out}, nil
}

// StashPop pops a stash entry (defaults to stash@{0}).
func (s *Service) StashPop(projectID, workDir, ref string) (GitOpResult, error) {
	_, targetDir, err := s.resolveWorkDir(projectID, workDir)
	if err != nil {
		return GitOpResult{}, err
	}
	args := []string{"stash", "pop"}
	if r := strings.TrimSpace(ref); r != "" {
		args = append(args, r)
	}
	res, err := runGit(targetDir, defaultGitTimeout, args...)
	out := strings.TrimSpace(res.stdout + "\n" + res.stderr)
	if err != nil {
		return GitOpResult{Success: false, Summary: "Stash pop failed", Output: out}, err
	}
	return GitOpResult{Success: true, Summary: "Applied stash", Output: out}, nil
}

// StashDrop drops a stash entry.
func (s *Service) StashDrop(projectID, workDir, ref string) error {
	_, targetDir, err := s.resolveWorkDir(projectID, workDir)
	if err != nil {
		return err
	}
	args := []string{"stash", "drop"}
	if r := strings.TrimSpace(ref); r != "" {
		args = append(args, r)
	}
	_, err = runGit(targetDir, defaultGitTimeout, args...)
	return err
}

// GetFileDiff returns parsed unified diff hunks for a staged, unstaged, or untracked working tree file.
func (s *Service) GetFileDiff(projectID, workDir, filePath string, staged bool) (FileDiff, error) {
	_, targetDir, err := s.resolveWorkDir(projectID, workDir)
	if err != nil {
		return FileDiff{}, err
	}
	clean := strings.TrimSpace(filePath)
	if clean == "" {
		return FileDiff{}, errors.New("file path is required")
	}

	args := []string{"diff", "--no-color", "--no-ext-diff", "--src-prefix=a/", "--dst-prefix=b/", "--unified=3"}
	if staged {
		args = append(args, "--cached")
	}
	args = append(args, "--", clean)

	res, err := runGitReadOnly(targetDir, defaultGitTimeout, args...)
	if err != nil {
		return FileDiff{}, err
	}

	raw := res.stdout
	if strings.TrimSpace(raw) == "" && !staged {
		// Check if it is an untracked file on disk and synthesize an all-additions diff.
		if _, trackErr := runGitReadOnly(targetDir, defaultGitTimeout, "ls-files", "--error-unmatch", "--", clean); trackErr != nil {
			abs := cleanAbsPath(filepath.Join(targetDir, filepath.FromSlash(clean)))
			if strings.HasPrefix(strings.ToLower(abs), strings.ToLower(cleanAbsPath(targetDir))) {
				if data, readErr := os.ReadFile(abs); readErr == nil {
					return synthesizeAddedFileDiff(clean, data), nil
				}
			}
		}
	}

	truncated := false
	if len(raw) > maxDiffOutputBytes {
		raw = raw[:maxDiffOutputBytes]
		truncated = true
	}

	parsed := ParseUnifiedDiff(raw)
	if len(parsed) == 0 {
		return FileDiff{
			Path:      clean,
			Status:    "M",
			Truncated: truncated,
			Hunks:     []DiffHunk{},
		}, nil
	}
	fd := parsed[0]
	fd.Truncated = fd.Truncated || truncated
	return fd, nil
}

func synthesizeAddedFileDiff(path string, data []byte) FileDiff {
	if isBinaryBytes(data) {
		return FileDiff{
			Path:   path,
			Status: "A",
			Binary: true,
			Hunks:  []DiffHunk{},
		}
	}
	truncated := false
	if len(data) > maxFileViewBytes {
		data = data[:maxFileViewBytes]
		truncated = true
	}
	content := strings.ReplaceAll(string(data), "\r\n", "\n")
	rawLines := strings.Split(content, "\n")
	if len(rawLines) > 0 && rawLines[len(rawLines)-1] == "" {
		rawLines = rawLines[:len(rawLines)-1]
	}
	lines := make([]DiffLine, 0, len(rawLines))
	for i, l := range rawLines {
		lines = append(lines, DiffLine{
			Kind:    "add",
			OldLine: 0,
			NewLine: i + 1,
			Content: l,
		})
	}
	return FileDiff{
		Path:      path,
		Status:    "A",
		Truncated: truncated,
		Additions: len(lines),
		Hunks: []DiffHunk{
			{
				Header:   fmt.Sprintf("@@ -0,0 +1,%d @@ (new file)", len(lines)),
				OldStart: 0,
				OldLines: 0,
				NewStart: 1,
				NewLines: len(lines),
				Lines:    lines,
			},
		},
	}
}

func isBinaryBytes(data []byte) bool {
	sample := data
	if len(sample) > 8192 {
		sample = sample[:8192]
	}
	return bytes.IndexByte(sample, 0) >= 0
}

// ListCommits returns paginated commit history for ref (defaults to HEAD).
func (s *Service) ListCommits(projectID, workDir, ref string, limit, skip int, pathFilter string) ([]CommitSummary, error) {
	_, targetDir, err := s.resolveWorkDir(projectID, workDir)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if skip < 0 {
		skip = 0
	}

	const (
		recSep = "\x1e"
		fldSep = "\x1f"
	)
	format := "%H" + fldSep + "%h" + fldSep + "%P" + fldSep + "%an" + fldSep + "%ae" + fldSep + "%aI" + fldSep + "%ar" + fldSep + "%s" + fldSep + "%b" + fldSep + "%D" + recSep

	args := []string{
		"log",
		fmt.Sprintf("-n%d", limit),
		fmt.Sprintf("--skip=%d", skip),
		"--format=" + format,
	}
	if r := strings.TrimSpace(ref); r != "" {
		args = append(args, r)
	}
	if p := strings.TrimSpace(pathFilter); p != "" {
		args = append(args, "--", p)
	}

	res, err := runGitReadOnly(targetDir, defaultGitTimeout, args...)
	if err != nil {
		// Unborn branch with no commits yet returns an error from git log.
		if strings.Contains(err.Error(), "does not have any commits") || strings.Contains(err.Error(), "unknown revision") {
			return []CommitSummary{}, nil
		}
		return nil, err
	}

	return parseCommitLogOutput(res.stdout, recSep, fldSep), nil
}

func parseCommitLogOutput(out, recSep, fldSep string) []CommitSummary {
	commits := make([]CommitSummary, 0)
	for _, rec := range strings.Split(out, recSep) {
		rec = strings.TrimLeft(rec, "\r\n")
		if strings.TrimSpace(rec) == "" {
			continue
		}
		parts := strings.Split(rec, fldSep)
		if len(parts) < 10 {
			continue
		}
		parents := strings.Fields(parts[2])
		if parents == nil {
			parents = []string{}
		}
		refs := parseDecorateRefs(parts[9])
		commits = append(commits, CommitSummary{
			SHA:          strings.TrimSpace(parts[0]),
			ShortSHA:     strings.TrimSpace(parts[1]),
			Parents:      parents,
			AuthorName:   strings.TrimSpace(parts[3]),
			AuthorEmail:  strings.TrimSpace(parts[4]),
			AuthorDate:   strings.TrimSpace(parts[5]),
			RelativeDate: strings.TrimSpace(parts[6]),
			Subject:      strings.TrimSpace(parts[7]),
			Body:         strings.TrimSpace(parts[8]),
			Refs:         refs,
		})
	}
	return commits
}

func parseDecorateRefs(raw string) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return []string{}
	}
	out := make([]string, 0)
	for _, part := range strings.Split(trimmed, ",") {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		if idx := strings.Index(p, " -> "); idx >= 0 {
			p = strings.TrimSpace(p[idx+4:])
		}
		out = append(out, p)
	}
	return out
}

// GetCommitDetail returns full commit metadata, file stats, and parsed unified diffs for one commit.
func (s *Service) GetCommitDetail(projectID, workDir, sha string) (CommitDetail, error) {
	_, targetDir, err := s.resolveWorkDir(projectID, workDir)
	if err != nil {
		return CommitDetail{}, err
	}
	cleanSHA := strings.TrimSpace(sha)
	if cleanSHA == "" {
		return CommitDetail{}, errors.New("commit sha is required")
	}

	const (
		recSep = "\x1e"
		fldSep = "\x1f"
	)
	format := "%H" + fldSep + "%h" + fldSep + "%P" + fldSep + "%an" + fldSep + "%ae" + fldSep + "%aI" + fldSep + "%ar" + fldSep + "%s" + fldSep + "%b" + fldSep + "%D" + recSep

	var (
		wg        sync.WaitGroup
		metaRes   cmdResult
		metaErr   error
		statRes   cmdResult
		diffRes   cmdResult
	)
	wg.Add(3)
	go func() {
		defer wg.Done()
		metaRes, metaErr = runGitReadOnly(targetDir, defaultGitTimeout, "show", "-s", "--format="+format, cleanSHA)
	}()
	go func() {
		defer wg.Done()
		statRes, _ = runGitReadOnly(targetDir, defaultGitTimeout, "show", "--format=", "--numstat", "--name-status", cleanSHA)
	}()
	go func() {
		defer wg.Done()
		diffRes, _ = runGitReadOnly(targetDir, defaultGitTimeout, "show", "--format=", "--no-color", "--no-ext-diff", "--src-prefix=a/", "--dst-prefix=b/", "--unified=3", cleanSHA)
	}()
	wg.Wait()

	if metaErr != nil {
		return CommitDetail{}, metaErr
	}
	commits := parseCommitLogOutput(metaRes.stdout, recSep, fldSep)
	if len(commits) == 0 {
		return CommitDetail{}, fmt.Errorf("commit %s not found", cleanSHA)
	}

	rawDiff := diffRes.stdout
	truncated := false
	if len(rawDiff) > maxDiffOutputBytes {
		rawDiff = rawDiff[:maxDiffOutputBytes]
		truncated = true
	}
	diffs := ParseUnifiedDiff(rawDiff)
	if truncated && len(diffs) > 0 {
		diffs[len(diffs)-1].Truncated = true
	}

	// Build file stats from diffs + fallback to name-status if diff truncated.
	files := make([]CommitFileStat, 0, len(diffs))
	totalAdd, totalDel := 0, 0
	for _, d := range diffs {
		totalAdd += d.Additions
		totalDel += d.Deletions
		files = append(files, CommitFileStat{
			Path:      d.Path,
			OldPath:   d.OldPath,
			Status:    d.Status,
			Additions: d.Additions,
			Deletions: d.Deletions,
		})
	}
	_ = statRes

	return CommitDetail{
		Commit:       commits[0],
		Additions:    totalAdd,
		Deletions:    totalDel,
		FilesChanged: len(files),
		Files:        files,
		Diffs:        diffs,
	}, nil
}

// ListRepoTree lists directories and files at dirPath for ref ("" = working tree, or a git ref like HEAD/branch/sha),
// enriched with last-commit info like GitHub's Code browser.
func (s *Service) ListRepoTree(projectID, workDir, ref, dirPath string) ([]TreeEntry, error) {
	_, targetDir, err := s.resolveWorkDir(projectID, workDir)
	if err != nil {
		return nil, err
	}
	cleanDir := strings.Trim(filepath.ToSlash(strings.TrimSpace(dirPath)), "/")
	cleanRef := strings.TrimSpace(ref)

	entries := make([]TreeEntry, 0)
	if cleanRef == "" || cleanRef == "WORKING_TREE" {
		absDir := targetDir
		if cleanDir != "" {
			absDir = cleanAbsPath(filepath.Join(targetDir, filepath.FromSlash(cleanDir)))
			if !strings.HasPrefix(strings.ToLower(absDir), strings.ToLower(cleanAbsPath(targetDir))) {
				return nil, errors.New("path escapes repository")
			}
		}
		dirItems, err := os.ReadDir(absDir)
		if err != nil {
			return nil, err
		}
		for _, item := range dirItems {
			name := item.Name()
			if name == ".git" {
				continue
			}
			relPath := name
			if cleanDir != "" {
				relPath = cleanDir + "/" + name
			}
			typ := "file"
			var sz int64
			if item.IsDir() {
				typ = "dir"
			} else if info, infoErr := item.Info(); infoErr == nil {
				sz = info.Size()
			}
			entries = append(entries, TreeEntry{
				Name: name,
				Path: relPath,
				Type: typ,
				Size: sz,
			})
		}
	} else {
		treeSpec := cleanRef
		if cleanDir != "" {
			treeSpec = cleanRef + ":" + cleanDir
		}
		res, err := runGitReadOnly(targetDir, defaultGitTimeout, "ls-tree", "-l", treeSpec)
		if err != nil {
			return []TreeEntry{}, nil
		}
		for _, rawLine := range strings.Split(res.stdout, "\n") {
			line := strings.TrimRight(rawLine, "\r")
			if line == "" {
				continue
			}
			tabIdx := strings.IndexByte(line, '\t')
			if tabIdx < 0 {
				continue
			}
			meta := strings.Fields(line[:tabIdx])
			name := unquoteGitPath(line[tabIdx+1:])
			if len(meta) < 4 {
				continue
			}
			typ := "file"
			if meta[1] == "tree" {
				typ = "dir"
			}
			sz, _ := strconv.ParseInt(meta[3], 10, 64)
			relPath := name
			if cleanDir != "" {
				relPath = cleanDir + "/" + name
			}
			entries = append(entries, TreeEntry{
				Name: name,
				Path: relPath,
				Type: typ,
				Size: sz,
			})
		}
	}

	// Sort directories first, then alphabetically (like GitHub).
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Type != entries[j].Type {
			return entries[i].Type == "dir"
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})

	// Enrich visible entries with last-commit info via a single fast git log pass first,
	// falling back to at most 12 per-entry queries for older untouched paths.
	logRef := cleanRef
	if logRef == "" || logRef == "WORKING_TREE" {
		logRef = "HEAD"
	}
	limit := len(entries)
	if limit > 40 {
		limit = 40
	}
	if limit > 0 {
		nameToIdx := make(map[string]int, limit)
		for i := 0; i < limit; i++ {
			nameToIdx[entries[i].Name] = i
		}
		const (
			recSep = "\x1e"
			fldSep = "\x1f"
		)
		logArgs := []string{"log", "-n250", "--name-only", "--format=" + recSep + "%h" + fldSep + "%s" + fldSep + "%cr", logRef}
		if cleanDir != "" {
			logArgs = append(logArgs, "--", cleanDir)
		}
		prefix := ""
		if cleanDir != "" {
			prefix = cleanDir + "/"
		}
		remaining := limit
		if r, e := runGitReadOnly(targetDir, defaultGitTimeout, logArgs...); e == nil {
			for _, rec := range strings.Split(r.stdout, recSep) {
				if remaining <= 0 {
					break
				}
				rec = strings.TrimSpace(rec)
				if rec == "" {
					continue
				}
				lines := strings.Split(rec, "\n")
				meta := strings.Split(strings.TrimRight(lines[0], "\r"), fldSep)
				if len(meta) < 3 {
					continue
				}
				for _, rawPath := range lines[1:] {
					p := strings.TrimSpace(strings.TrimRight(rawPath, "\r"))
					if p == "" {
						continue
					}
					p = unquoteGitPath(p)
					if prefix != "" {
						if !strings.HasPrefix(p, prefix) {
							continue
						}
						p = p[len(prefix):]
					}
					seg := p
					if slash := strings.IndexByte(p, '/'); slash >= 0 {
						seg = p[:slash]
					}
					if idx, ok := nameToIdx[seg]; ok && entries[idx].LastCommitSHA == "" {
						entries[idx].LastCommitSHA = meta[0]
						entries[idx].LastCommitMessage = meta[1]
						entries[idx].LastCommitDate = meta[2]
						remaining--
						if remaining <= 0 {
							break
						}
					}
				}
			}
		}

		// Fallback for a small bounded set of older entries untouched in the last 250 commits.
		if remaining > 0 {
			const maxFallback = 12
			var wg sync.WaitGroup
			sem := make(chan struct{}, 6)
			scheduled := 0
			for i := 0; i < limit && scheduled < maxFallback; i++ {
				if entries[i].LastCommitSHA != "" {
					continue
				}
				scheduled++
				wg.Add(1)
				go func(idx int) {
					defer wg.Done()
					sem <- struct{}{}
					defer func() { <-sem }()
					r, e := runGitReadOnly(targetDir, defaultGitTimeout, "log", "-n1", "--format=%h"+fldSep+"%s"+fldSep+"%cr", logRef, "--", entries[idx].Path)
					if e != nil {
						return
					}
					parts := strings.Split(strings.TrimSpace(r.stdout), fldSep)
					if len(parts) == 3 {
						entries[idx].LastCommitSHA = parts[0]
						entries[idx].LastCommitMessage = parts[1]
						entries[idx].LastCommitDate = parts[2]
					}
				}(i)
			}
			wg.Wait()
		}
	}

	return entries, nil
}

// GetRepoFileContent reads a repository file from the working tree or a specific git ref.
func (s *Service) GetRepoFileContent(projectID, workDir, ref, filePath string) (FileContent, error) {
	_, targetDir, err := s.resolveWorkDir(projectID, workDir)
	if err != nil {
		return FileContent{}, err
	}
	cleanPath := strings.Trim(filepath.ToSlash(strings.TrimSpace(filePath)), "/")
	if cleanPath == "" {
		return FileContent{}, errors.New("file path is required")
	}
	cleanRef := strings.TrimSpace(ref)

	var data []byte
	if cleanRef == "" || cleanRef == "WORKING_TREE" {
		abs := cleanAbsPath(filepath.Join(targetDir, filepath.FromSlash(cleanPath)))
		if !strings.HasPrefix(strings.ToLower(abs), strings.ToLower(cleanAbsPath(targetDir))) {
			return FileContent{}, errors.New("path escapes repository")
		}
		data, err = os.ReadFile(abs)
		if err != nil {
			return FileContent{}, err
		}
	} else {
		res, gErr := runGitReadOnly(targetDir, defaultGitTimeout, "show", cleanRef+":"+cleanPath)
		if gErr != nil {
			return FileContent{}, gErr
		}
		data = []byte(res.stdout)
	}

	size := int64(len(data))
	tabularFmt := tabular.DetectFormat(cleanPath)
	if tabularFmt == "xlsx" {
		tbl, tErr := tabular.ParseBytes(cleanPath, data)
		if tErr == nil {
			totalLines := 0
			for _, sh := range tbl.Sheets {
				totalLines += sh.TotalRows
			}
			return FileContent{
				Path:      cleanPath,
				Ref:       cleanRef,
				Binary:    false,
				Size:      size,
				LineCount: totalLines,
				Table:     &tbl,
			}, nil
		}
	}
	if isBinaryBytes(data) {
		return FileContent{
			Path:   cleanPath,
			Ref:    cleanRef,
			Binary: true,
			Size:   size,
		}, nil
	}
	truncated := false
	maxBytes := maxFileViewBytes
	if tabularFmt == "csv" || tabularFmt == "tsv" {
		maxBytes = tabular.MaxTextBytes
	}
	if len(data) > maxBytes {
		data = data[:maxBytes]
		truncated = true
	}
	content := strings.ReplaceAll(string(data), "\r\n", "\n")
	lineCount := 0
	if content != "" {
		lineCount = strings.Count(content, "\n") + 1
		if strings.HasSuffix(content, "\n") {
			lineCount--
		}
	}
	return FileContent{
		Path:      cleanPath,
		Ref:       cleanRef,
		Content:   content,
		Binary:    false,
		Truncated: truncated,
		Size:      size,
		LineCount: lineCount,
	}, nil
}

// CompareRefs compares baseRef...headRef like GitHub's Compare view.
func (s *Service) CompareRefs(projectID, workDir, baseRef, headRef string) (CompareResult, error) {
	_, targetDir, err := s.resolveWorkDir(projectID, workDir)
	if err != nil {
		return CompareResult{}, err
	}
	base := strings.TrimSpace(baseRef)
	head := strings.TrimSpace(headRef)
	if base == "" || head == "" {
		return CompareResult{}, errors.New("base and head refs are required")
	}

	const (
		recSep = "\x1e"
		fldSep = "\x1f"
	)
	format := "%H" + fldSep + "%h" + fldSep + "%P" + fldSep + "%an" + fldSep + "%ae" + fldSep + "%aI" + fldSep + "%ar" + fldSep + "%s" + fldSep + "%b" + fldSep + "%D" + recSep

	var (
		wg        sync.WaitGroup
		countsRes cmdResult
		logRes    cmdResult
		diffRes   cmdResult
		diffErr   error
	)
	wg.Add(3)
	go func() {
		defer wg.Done()
		countsRes, _ = runGitReadOnly(targetDir, defaultGitTimeout, "rev-list", "--left-right", "--count", base+"..."+head)
	}()
	go func() {
		defer wg.Done()
		logRes, _ = runGitReadOnly(targetDir, defaultGitTimeout, "log", "-n100", "--format="+format, base+".."+head)
	}()
	go func() {
		defer wg.Done()
		diffRes, diffErr = runGitReadOnly(targetDir, defaultGitTimeout, "diff", "--no-color", "--no-ext-diff", "--src-prefix=a/", "--dst-prefix=b/", "--unified=3", base+"..."+head)
	}()
	wg.Wait()

	if diffErr != nil {
		return CompareResult{}, diffErr
	}

	behind, ahead := 0, 0
	if fields := strings.Fields(countsRes.stdout); len(fields) == 2 {
		behind, _ = strconv.Atoi(fields[0])
		ahead, _ = strconv.Atoi(fields[1])
	}

	rawDiff := diffRes.stdout
	if len(rawDiff) > maxDiffOutputBytes {
		rawDiff = rawDiff[:maxDiffOutputBytes]
	}
	diffs := ParseUnifiedDiff(rawDiff)
	files := make([]CommitFileStat, 0, len(diffs))
	totalAdd, totalDel := 0, 0
	for _, d := range diffs {
		totalAdd += d.Additions
		totalDel += d.Deletions
		files = append(files, CommitFileStat{
			Path:      d.Path,
			OldPath:   d.OldPath,
			Status:    d.Status,
			Additions: d.Additions,
			Deletions: d.Deletions,
		})
	}

	return CompareResult{
		BaseRef:      base,
		HeadRef:      head,
		Ahead:        ahead,
		Behind:       behind,
		Commits:      parseCommitLogOutput(logRes.stdout, recSep, fldSep),
		Files:        files,
		Diffs:        diffs,
		Additions:    totalAdd,
		Deletions:    totalDel,
		FilesChanged: len(files),
	}, nil
}

var hunkHeaderRegex = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

// ParseUnifiedDiff parses standard git unified diff output into structured per-file hunks and numbered lines.
func ParseUnifiedDiff(raw string) []FileDiff {
	if strings.TrimSpace(raw) == "" {
		return []FileDiff{}
	}
	var (
		files   []FileDiff
		curFile *FileDiff
		curHunk *DiffHunk
		oldLine int
		newLine int
	)

	flushHunk := func() {
		if curFile != nil && curHunk != nil {
			curFile.Hunks = append(curFile.Hunks, *curHunk)
			curHunk = nil
		}
	}
	flushFile := func() {
		flushHunk()
		if curFile != nil {
			files = append(files, *curFile)
			curFile = nil
		}
	}

	for _, rawLine := range strings.Split(raw, "\n") {
		line := strings.TrimRight(rawLine, "\r")

		if strings.HasPrefix(line, "diff --git ") {
			flushFile()
			oldP, newP := parseDiffGitPaths(line)
			curFile = &FileDiff{
				Path:    newP,
				OldPath: oldP,
				Status:  "M",
				Hunks:   []DiffHunk{},
			}
			continue
		}
		if curFile == nil {
			continue
		}

		if curHunk == nil {
			switch {
			case strings.HasPrefix(line, "new file mode "):
				curFile.Status = "A"
				continue
			case strings.HasPrefix(line, "deleted file mode "):
				curFile.Status = "D"
				continue
			case strings.HasPrefix(line, "rename from "):
				curFile.Status = "R"
				curFile.OldPath = strings.TrimPrefix(line, "rename from ")
				continue
			case strings.HasPrefix(line, "rename to "):
				curFile.Status = "R"
				curFile.Path = strings.TrimPrefix(line, "rename to ")
				continue
			case strings.HasPrefix(line, "Binary files ") || strings.HasPrefix(line, "GIT binary patch"):
				curFile.Binary = true
				continue
			case strings.HasPrefix(line, "+++ "):
				p := strings.TrimPrefix(line, "+++ ")
				if p != "/dev/null" {
					curFile.Path = strings.TrimPrefix(unquoteGitPath(p), "b/")
				}
				continue
			case strings.HasPrefix(line, "--- "):
				p := strings.TrimPrefix(line, "--- ")
				if p != "/dev/null" {
					curFile.OldPath = strings.TrimPrefix(unquoteGitPath(p), "a/")
				}
				continue
			}
		}

		if strings.HasPrefix(line, "@@ ") {
			flushHunk()
			m := hunkHeaderRegex.FindStringSubmatch(line)
			if len(m) == 5 {
				os1, _ := strconv.Atoi(m[1])
				ol := 1
				if m[2] != "" {
					ol, _ = strconv.Atoi(m[2])
				}
				ns1, _ := strconv.Atoi(m[3])
				nl := 1
				if m[4] != "" {
					nl, _ = strconv.Atoi(m[4])
				}
				oldLine = os1
				newLine = ns1
				curHunk = &DiffHunk{
					Header:   line,
					OldStart: os1,
					OldLines: ol,
					NewStart: ns1,
					NewLines: nl,
					Lines:    []DiffLine{},
				}
			}
			continue
		}

		if curHunk == nil {
			continue
		}

		switch {
		case strings.HasPrefix(line, "+"):
			curFile.Additions++
			curHunk.Lines = append(curHunk.Lines, DiffLine{
				Kind:    "add",
				OldLine: 0,
				NewLine: newLine,
				Content: line[1:],
			})
			newLine++
		case strings.HasPrefix(line, "-"):
			curFile.Deletions++
			curHunk.Lines = append(curHunk.Lines, DiffLine{
				Kind:    "del",
				OldLine: oldLine,
				NewLine: 0,
				Content: line[1:],
			})
			oldLine++
		case strings.HasPrefix(line, " "):
			curHunk.Lines = append(curHunk.Lines, DiffLine{
				Kind:    "context",
				OldLine: oldLine,
				NewLine: newLine,
				Content: line[1:],
			})
			oldLine++
			newLine++
		case strings.HasPrefix(line, `\`):
			curHunk.Lines = append(curHunk.Lines, DiffLine{
				Kind:    "meta",
				Content: line,
			})
		}
	}

	flushFile()
	if files == nil {
		return []FileDiff{}
	}
	return files
}

func parseDiffGitPaths(header string) (oldPath, newPath string) {
	rest := strings.TrimPrefix(header, "diff --git ")
	idx := strings.Index(rest, " b/")
	if idx > 0 {
		aPart := strings.TrimPrefix(rest[:idx], "a/")
		bPart := rest[idx+3:]
		return unquoteGitPath(aPart), unquoteGitPath(bPart)
	}
	fields := strings.Fields(rest)
	if len(fields) >= 2 {
		return strings.TrimPrefix(unquoteGitPath(fields[0]), "a/"), strings.TrimPrefix(unquoteGitPath(fields[1]), "b/")
	}
	return "", ""
}
