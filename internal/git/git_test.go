package git

import (
	"os"
	"path/filepath"
	"testing"

	"cardivore/internal/store"
)

func setupTestGitRepo(t *testing.T) (*store.Store, *Service, store.Project) {
	t.Helper()
	dataDir := t.TempDir()
	dbPath := filepath.Join(dataDir, "cardivore.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	repoDir := filepath.Join(t.TempDir(), "sample-repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatalf("mkdir repo: %v", err)
	}

	proj, err := st.CreateProject(store.CreateProjectInput{
		Name:   "Sample Repo",
		Folder: repoDir,
	})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}

	svc := NewService(st)
	return st, svc, proj
}

func initRepoWithCommit(t *testing.T, svc *Service, proj store.Project) {
	t.Helper()
	if _, err := svc.InitRepo(proj.ID); err != nil {
		t.Fatalf("InitRepo: %v", err)
	}
	if _, err := runGit(proj.Folder, defaultGitTimeout, "config", "user.name", "Cardivore Test"); err != nil {
		t.Fatalf("git config user.name: %v", err)
	}
	if _, err := runGit(proj.Folder, defaultGitTimeout, "config", "user.email", "test@cardivore.local"); err != nil {
		t.Fatalf("git config user.email: %v", err)
	}
	readme := filepath.Join(proj.Folder, "README.md")
	if err := os.WriteFile(readme, []byte("# Sample\nline 2\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	if err := svc.StageFiles(proj.ID, "", nil); err != nil {
		t.Fatalf("StageFiles: %v", err)
	}
	if _, err := svc.Commit(proj.ID, "", "Initial commit", false); err != nil {
		t.Fatalf("Commit: %v", err)
	}
}

func TestParseGitHubRemoteURL(t *testing.T) {
	cases := []struct {
		raw   string
		owner string
		repo  string
		ok    bool
	}{
		{"https://github.com/octocat/hello-world.git", "octocat", "hello-world", true},
		{"https://github.com/octocat/hello-world", "octocat", "hello-world", true},
		{"git@github.com:octocat/hello-world.git", "octocat", "hello-world", true},
		{"ssh://git@github.com/octocat/hello-world.git", "octocat", "hello-world", true},
		{"https://gitlab.com/octocat/hello-world.git", "", "", false},
	}
	for _, tc := range cases {
		owner, repo, webURL, ok := ParseGitHubRemoteURL(tc.raw)
		if ok != tc.ok || owner != tc.owner || repo != tc.repo {
			t.Errorf("ParseGitHubRemoteURL(%q) = (%q, %q, %q, %v), want (%q, %q, %v)",
				tc.raw, owner, repo, webURL, ok, tc.owner, tc.repo, tc.ok)
		}
	}
}

func TestRepoInfoNonGitAndGit(t *testing.T) {
	_, svc, proj := setupTestGitRepo(t)

	info, err := svc.GetRepoInfo(proj.ID, "")
	if err != nil {
		t.Fatalf("GetRepoInfo non-git: %v", err)
	}
	if info.IsGitRepo {
		t.Fatalf("expected IsGitRepo=false before git init")
	}

	initRepoWithCommit(t, svc, proj)
	if err := svc.AddRemote(proj.ID, "", "origin", "https://github.com/acme/cardivore-demo.git"); err != nil {
		t.Fatalf("AddRemote: %v", err)
	}

	info, err = svc.GetRepoInfo(proj.ID, "")
	if err != nil {
		t.Fatalf("GetRepoInfo git: %v", err)
	}
	if !info.IsGitRepo {
		t.Fatalf("expected IsGitRepo=true")
	}
	if info.Branch == "" || info.HeadSHA == "" {
		t.Fatalf("expected non-empty branch and head sha, got %+v", info)
	}
	if !info.HasGitHubRemote || info.GitHubOwner != "acme" || info.GitHubRepo != "cardivore-demo" {
		t.Fatalf("expected GitHub remote parsed, got %+v", info)
	}
	if info.Dirty {
		t.Fatalf("expected clean repo initially")
	}
}

func TestWorktreeLifecycleAndBranchSwitchDirtyWarning(t *testing.T) {
	_, svc, proj := setupTestGitRepo(t)
	initRepoWithCommit(t, svc, proj)

	// Create a feature branch without checking it out.
	if err := svc.CreateBranch(proj.ID, "", "feat/alpha", "", false); err != nil {
		t.Fatalf("CreateBranch: %v", err)
	}

	// Dirty the main working tree and verify SwitchBranch blocks cleanly with dirty file list.
	if err := os.WriteFile(filepath.Join(proj.Folder, "README.md"), []byte("# Sample\nmodified\n"), 0o644); err != nil {
		t.Fatalf("modify README: %v", err)
	}
	if err := os.WriteFile(filepath.Join(proj.Folder, "untracked.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatalf("write untracked: %v", err)
	}

	res, err := svc.SwitchBranch(proj.ID, "", "feat/alpha", false, "", false)
	if err != nil {
		t.Fatalf("SwitchBranch dirty: %v", err)
	}
	if !res.BlockedByDirty || res.Switched {
		t.Fatalf("expected BlockedByDirty=true, Switched=false, got %+v", res)
	}
	if len(res.DirtyFiles) != 2 {
		t.Fatalf("expected 2 dirty files, got %+v", res.DirtyFiles)
	}

	// Create a worktree for a brand-new branch while main repo is still dirty!
	wt, err := svc.CreateWorktree(proj.ID, CreateWorktreeInput{
		BranchName:      "feat/wt-isolated",
		CreateNewBranch: true,
	})
	if err != nil {
		t.Fatalf("CreateWorktree: %v", err)
	}
	if wt.Branch != "feat/wt-isolated" || wt.IsMain {
		t.Fatalf("unexpected worktree info: %+v", wt)
	}

	// Verify ListWorktrees returns both main and new worktree with accurate dirty flags.
	wts, err := svc.ListWorktrees(proj.ID)
	if err != nil {
		t.Fatalf("ListWorktrees: %v", err)
	}
	if len(wts) != 2 {
		t.Fatalf("expected 2 worktrees, got %d", len(wts))
	}
	if !wts[0].IsMain || !wts[0].Dirty {
		t.Fatalf("expected main worktree dirty, got %+v", wts[0])
	}
	if wts[1].IsMain || wts[1].Dirty {
		t.Fatalf("expected new worktree clean, got %+v", wts[1])
	}

	// Attempting to switch main repo to branch already checked out in worktree returns ExistingWorktreePath.
	existingRes, err := svc.SwitchBranch(proj.ID, "", "feat/wt-isolated", false, "", false)
	if err != nil {
		t.Fatalf("SwitchBranch existing worktree: %v", err)
	}
	if !samePath(existingRes.ExistingWorktreePath, wt.Path) {
		t.Fatalf("expected ExistingWorktreePath=%q, got %+v", wt.Path, existingRes)
	}

	// StashAndSwitchBranch should safely stash dirty files and switch to feat/alpha.
	stashRes, err := svc.StashAndSwitchBranch(proj.ID, "", "feat/alpha", false, "")
	if err != nil {
		t.Fatalf("StashAndSwitchBranch: %v", err)
	}
	if !stashRes.Switched || !stashRes.Stashed || stashRes.Branch != "feat/alpha" {
		t.Fatalf("unexpected stash switch result: %+v", stashRes)
	}

	// Remove the worktree cleanly.
	if err := svc.RemoveWorktree(proj.ID, wt.Path, false); err != nil {
		t.Fatalf("RemoveWorktree: %v", err)
	}
	wtsAfter, err := svc.ListWorktrees(proj.ID)
	if err != nil {
		t.Fatalf("ListWorktrees after remove: %v", err)
	}
	if len(wtsAfter) != 1 {
		t.Fatalf("expected 1 worktree after remove, got %d", len(wtsAfter))
	}
}

func TestViewerDiffCommitsTreeAndCompare(t *testing.T) {
	_, svc, proj := setupTestGitRepo(t)
	initRepoWithCommit(t, svc, proj)

	// Modify README and create a new file to test status + diffs.
	if err := os.WriteFile(filepath.Join(proj.Folder, "README.md"), []byte("# Sample\nline 2\nline 3\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	if err := os.WriteFile(filepath.Join(proj.Folder, "notes.txt"), []byte("alpha\nbeta\n"), 0o644); err != nil {
		t.Fatalf("write notes: %v", err)
	}

	st, err := svc.GetStatus(proj.ID, "")
	if err != nil {
		t.Fatalf("GetStatus: %v", err)
	}
	if len(st.Files) != 2 {
		t.Fatalf("expected 2 changed files, got %+v", st.Files)
	}

	modDiff, err := svc.GetFileDiff(proj.ID, "", "README.md", false)
	if err != nil {
		t.Fatalf("GetFileDiff modified: %v", err)
	}
	if modDiff.Additions != 1 || len(modDiff.Hunks) == 0 {
		t.Fatalf("expected 1 addition hunk in README diff, got %+v", modDiff)
	}

	newDiff, err := svc.GetFileDiff(proj.ID, "", "notes.txt", false)
	if err != nil {
		t.Fatalf("GetFileDiff untracked: %v", err)
	}
	if newDiff.Status != "A" || newDiff.Additions != 2 {
		t.Fatalf("expected synthetic 2-line added diff, got %+v", newDiff)
	}

	// Stage and commit on a new branch, then compare against base.
	baseInfo, _ := svc.GetRepoInfo(proj.ID, "")
	baseBranch := baseInfo.Branch

	if err := svc.CreateBranch(proj.ID, "", "feat/docs", "", true); err != nil {
		t.Fatalf("CreateBranch checkout: %v", err)
	}
	if err := svc.StageFiles(proj.ID, "", nil); err != nil {
		t.Fatalf("StageFiles: %v", err)
	}
	if _, err := svc.Commit(proj.ID, "", "Add notes and expand readme", false); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	commits, err := svc.ListCommits(proj.ID, "", "", 10, 0, "")
	if err != nil {
		t.Fatalf("ListCommits: %v", err)
	}
	if len(commits) != 2 {
		t.Fatalf("expected 2 commits, got %d", len(commits))
	}

	detail, err := svc.GetCommitDetail(proj.ID, "", commits[0].SHA)
	if err != nil {
		t.Fatalf("GetCommitDetail: %v", err)
	}
	if detail.FilesChanged != 2 || detail.Additions != 3 {
		t.Fatalf("unexpected commit detail stats: %+v", detail)
	}

	tree, err := svc.ListRepoTree(proj.ID, "", "HEAD", "")
	if err != nil {
		t.Fatalf("ListRepoTree: %v", err)
	}
	if len(tree) != 2 {
		t.Fatalf("expected 2 tree entries, got %+v", tree)
	}

	fc, err := svc.GetRepoFileContent(proj.ID, "", "HEAD", "notes.txt")
	if err != nil {
		t.Fatalf("GetRepoFileContent: %v", err)
	}
	if fc.LineCount != 2 || fc.Content != "alpha\nbeta\n" {
		t.Fatalf("unexpected file content: %+v", fc)
	}

	cmp, err := svc.CompareRefs(proj.ID, "", baseBranch, "feat/docs")
	if err != nil {
		t.Fatalf("CompareRefs: %v", err)
	}
	if cmp.Ahead != 1 || cmp.FilesChanged != 2 {
		t.Fatalf("unexpected CompareRefs: %+v", cmp)
	}
}
