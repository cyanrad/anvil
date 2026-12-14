package git

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"steel/internal/store"
)

func setupTestGitRepo(t *testing.T) (*store.Store, *Service, store.Project) {
	t.Helper()
	dataDir := t.TempDir()
	dbPath := filepath.Join(dataDir, "steel.db")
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
	if _, err := runGit(proj.Folder, defaultGitTimeout, "config", "user.name", "Steel Test"); err != nil {
		t.Fatalf("git config user.name: %v", err)
	}
	if _, err := runGit(proj.Folder, defaultGitTimeout, "config", "user.email", "test@steel.local"); err != nil {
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
	if err := svc.AddRemote(proj.ID, "", "origin", "https://github.com/acme/steel-demo.git"); err != nil {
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
	if !info.HasGitHubRemote || info.GitHubOwner != "acme" || info.GitHubRepo != "steel-demo" {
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

func TestSubdirectoryProjectInsideGitRepo(t *testing.T) {
	st, svc, rootProj := setupTestGitRepo(t)
	initRepoWithCommit(t, svc, rootProj)

	// Create a sibling directory with a tracked file and a subdirectory (.claude) used as the project folder.
	sqlDir := filepath.Join(rootProj.Folder, "layers", "modl")
	subDir := filepath.Join(rootProj.Folder, ".claude")
	if err := os.MkdirAll(sqlDir, 0o755); err != nil {
		t.Fatalf("mkdir sqlDir: %v", err)
	}
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatalf("mkdir subDir: %v", err)
	}
	sqlFile := filepath.Join(sqlDir, "query.sql")
	if err := os.WriteFile(sqlFile, []byte("SELECT 1;\n"), 0o644); err != nil {
		t.Fatalf("write sqlFile: %v", err)
	}
	if err := svc.StageFiles(rootProj.ID, "", nil); err != nil {
		t.Fatalf("StageFiles: %v", err)
	}
	if _, err := svc.Commit(rootProj.ID, "", "Add query.sql", false); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	subProj, err := st.CreateProject(store.CreateProjectInput{
		Name:   "Subdir Project",
		Folder: subDir,
	})
	if err != nil {
		t.Fatalf("create sub project: %v", err)
	}

	// Modify tracked file outside .claude and add an untracked file outside .claude.
	if err := os.WriteFile(sqlFile, []byte("SELECT 1;\nSELECT 2;\n"), 0o644); err != nil {
		t.Fatalf("modify sqlFile: %v", err)
	}
	newFile := filepath.Join(sqlDir, "extra.sql")
	if err := os.WriteFile(newFile, []byte("SELECT 3;\n"), 0o644); err != nil {
		t.Fatalf("write newFile: %v", err)
	}

	info, err := svc.GetRepoInfo(subProj.ID, "")
	if err != nil {
		t.Fatalf("GetRepoInfo: %v", err)
	}
	if !info.IsGitRepo || !samePath(info.WorkDir, rootProj.Folder) {
		t.Fatalf("expected repo root %q as WorkDir, got %+v", rootProj.Folder, info)
	}

	stRes, err := svc.GetStatus(subProj.ID, "")
	if err != nil {
		t.Fatalf("GetStatus: %v", err)
	}
	if len(stRes.Files) != 2 {
		t.Fatalf("expected 2 changed files, got %+v", stRes.Files)
	}

	modDiff, err := svc.GetFileDiff(subProj.ID, "", "layers/modl/query.sql", false)
	if err != nil {
		t.Fatalf("GetFileDiff modified: %v", err)
	}
	if modDiff.Additions != 1 || len(modDiff.Hunks) == 0 {
		t.Fatalf("expected parsed diff hunks for sibling file from subdir project, got %+v", modDiff)
	}

	newDiff, err := svc.GetFileDiff(subProj.ID, "", "layers/modl/extra.sql", false)
	if err != nil {
		t.Fatalf("GetFileDiff untracked: %v", err)
	}
	if newDiff.Status != "A" || newDiff.Additions != 1 || len(newDiff.Hunks) == 0 {
		t.Fatalf("expected synthetic diff for untracked sibling file from subdir project, got %+v", newDiff)
	}

	// Stage, diff staged, and unstage the sibling file from the subdirectory project.
	if err := svc.StageFiles(subProj.ID, "", []string{"layers/modl/query.sql"}); err != nil {
		t.Fatalf("StageFiles from subdir project: %v", err)
	}
	stagedDiff, err := svc.GetFileDiff(subProj.ID, "", "layers/modl/query.sql", true)
	if err != nil {
		t.Fatalf("GetFileDiff staged: %v", err)
	}
	if stagedDiff.Additions != 1 || len(stagedDiff.Hunks) == 0 {
		t.Fatalf("expected staged diff hunks, got %+v", stagedDiff)
	}
	if err := svc.UnstageFiles(subProj.ID, "", []string{"layers/modl/query.sql"}); err != nil {
		t.Fatalf("UnstageFiles from subdir project: %v", err)
	}

	// Working-tree Code browser should read from the repository root, not only .claude.
	fc, err := svc.GetRepoFileContent(subProj.ID, "", "", "layers/modl/query.sql")
	if err != nil {
		t.Fatalf("GetRepoFileContent working tree: %v", err)
	}
	if fc.LineCount != 2 {
		t.Fatalf("expected 2 lines in working tree file, got %+v", fc)
	}
}

func makeMinimalXLSXBytes(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	entries := map[string]string{
		"xl/workbook.xml": `<?xml version="1.0" encoding="UTF-8"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Sales" sheetId="1" r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Target="worksheets/sheet1.xml"/></Relationships>`,
		"xl/worksheets/sheet1.xml": `<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>Region</t></is></c><c r="B1" t="inlineStr"><is><t>Total</t></is></c></row><row r="2"><c r="A2" t="inlineStr"><is><t>UAE</t></is></c><c r="B2"><v>420</v></c></row></sheetData></worksheet>`,
	}
	for name, body := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create: %v", err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatalf("zip write: %v", err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

func TestGetRepoFileContentXLSXWorkingTreeAndCommit(t *testing.T) {
	_, svc, proj := setupTestGitRepo(t)
	initRepoWithCommit(t, svc, proj)

	xlsxPath := filepath.Join(proj.Folder, "reports", "sales.xlsx")
	if err := os.MkdirAll(filepath.Dir(xlsxPath), 0o755); err != nil {
		t.Fatalf("mkdir reports: %v", err)
	}
	if err := os.WriteFile(xlsxPath, makeMinimalXLSXBytes(t), 0o644); err != nil {
		t.Fatalf("write xlsx: %v", err)
	}

	// Working tree read parses XLSX directly into FileContent.Table.
	wt, err := svc.GetRepoFileContent(proj.ID, "", "WORKING_TREE", "reports/sales.xlsx")
	if err != nil {
		t.Fatalf("GetRepoFileContent working tree xlsx: %v", err)
	}
	if wt.Binary || wt.Table == nil || len(wt.Table.Sheets) != 1 {
		t.Fatalf("expected parsed xlsx table in working tree, got %+v", wt)
	}
	if wt.Table.Sheets[0].Name != "Sales" || wt.Table.Sheets[0].Rows[0][0] != "UAE" || wt.Table.Sheets[0].Rows[0][1] != "420" {
		t.Fatalf("unexpected xlsx sheet content: %+v", wt.Table.Sheets[0])
	}

	// Committed ref read (git show HEAD:reports/sales.xlsx) also preserves raw binary bytes and parses XLSX.
	if err := svc.StageFiles(proj.ID, "", []string{"reports/sales.xlsx"}); err != nil {
		t.Fatalf("stage xlsx: %v", err)
	}
	if _, err := svc.Commit(proj.ID, "", "Add sales xlsx", false); err != nil {
		t.Fatalf("commit xlsx: %v", err)
	}
	fromHead, err := svc.GetRepoFileContent(proj.ID, "", "HEAD", "reports/sales.xlsx")
	if err != nil {
		t.Fatalf("GetRepoFileContent HEAD xlsx: %v", err)
	}
	if fromHead.Binary || fromHead.Table == nil || len(fromHead.Table.Sheets) != 1 || fromHead.Table.Sheets[0].Rows[0][1] != "420" {
		t.Fatalf("expected parsed xlsx table from HEAD ref, got %+v", fromHead)
	}
}
