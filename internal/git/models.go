package git

import "steel/internal/tabular"

// RemoteInfo describes a configured git remote and parsed GitHub coordinates when applicable.
type RemoteInfo struct {
	Name        string `json:"name"`
	URL         string `json:"url"`
	IsGitHub    bool   `json:"isGitHub"`
	GitHubOwner string `json:"githubOwner"`
	GitHubRepo  string `json:"githubRepo"`
	WebURL      string `json:"webUrl"`
}

// RepoInfo summarizes git repository state for a project or one of its worktrees.
type RepoInfo struct {
	IsGitRepo       bool         `json:"isGitRepo"`
	RepoRoot        string       `json:"repoRoot"`
	MainWorktree    string       `json:"mainWorktree"`
	WorkDir         string       `json:"workDir"`
	IsWorktree      bool         `json:"isWorktree"`
	Branch          string       `json:"branch"`
	HeadSHA         string       `json:"headSha"`
	Detached        bool         `json:"detached"`
	Upstream        string       `json:"upstream"`
	Ahead           int          `json:"ahead"`
	Behind          int          `json:"behind"`
	Dirty           bool         `json:"dirty"`
	ChangedCount    int          `json:"changedCount"`
	StagedCount     int          `json:"stagedCount"`
	UnstagedCount   int          `json:"unstagedCount"`
	UntrackedCount  int          `json:"untrackedCount"`
	Remotes         []RemoteInfo `json:"remotes"`
	DefaultRemote   string       `json:"defaultRemote"`
	HasGitHubRemote bool         `json:"hasGitHubRemote"`
	GitHubOwner     string       `json:"githubOwner"`
	GitHubRepo      string       `json:"githubRepo"`
	GitHubURL       string       `json:"githubUrl"`
	Error           string       `json:"error,omitempty"`
}

// BranchInfo represents one local or remote-tracking git branch.
type BranchInfo struct {
	Name          string `json:"name"`
	ShortName     string `json:"shortName"`
	IsCurrent     bool   `json:"isCurrent"`
	IsRemote      bool   `json:"isRemote"`
	Remote        string `json:"remote"`
	Upstream      string `json:"upstream"`
	Ahead         int    `json:"ahead"`
	Behind        int    `json:"behind"`
	CommitSHA     string `json:"commitSha"`
	CommitSubject string `json:"commitSubject"`
	CommitDate    string `json:"commitDate"`
	WorktreePath  string `json:"worktreePath"`
}

// WorktreeInfo represents one git worktree belonging to a project repository.
type WorktreeInfo struct {
	Path         string `json:"path"`
	Name         string `json:"name"`
	Branch       string `json:"branch"`
	HeadSHA      string `json:"headSha"`
	Detached     bool   `json:"detached"`
	IsMain       bool   `json:"isMain"`
	Locked       bool   `json:"locked"`
	Prunable     bool   `json:"prunable"`
	Dirty        bool   `json:"dirty"`
	ChangedCount int    `json:"changedCount"`
}

// CreateWorktreeInput configures creating a new git worktree.
type CreateWorktreeInput struct {
	BranchName      string `json:"branchName"`
	CreateNewBranch bool   `json:"createNewBranch"`
	BaseRef         string `json:"baseRef"`
	CustomPath      string `json:"customPath"`
}

// DirtyFile describes one uncommitted file blocking or warning during branch/worktree switch.
type DirtyFile struct {
	Path   string `json:"path"`
	Status string `json:"status"` // M | A | D | R | ? | U
}

// SwitchBranchResult reports the outcome of a branch switch request.
type SwitchBranchResult struct {
	Switched              bool        `json:"switched"`
	Branch                string      `json:"branch"`
	WorkDir               string      `json:"workDir"`
	BlockedByDirty        bool        `json:"blockedByDirty"`
	DirtyFiles            []DirtyFile `json:"dirtyFiles"`
	ExistingWorktreePath  string      `json:"existingWorktreePath"`
	Stashed               bool        `json:"stashed"`
	Message               string      `json:"message"`
}

// FileChange describes one file in git status.
type FileChange struct {
	Path           string `json:"path"`
	OldPath        string `json:"oldPath"`
	IndexStatus    string `json:"indexStatus"`
	WorkTreeStatus string `json:"workTreeStatus"`
	Status         string `json:"status"` // M | A | D | R | C | ? | U
	Staged         bool   `json:"staged"`
	Unstaged       bool   `json:"unstaged"`
	Untracked      bool   `json:"untracked"`
	Conflicted     bool   `json:"conflicted"`
	Additions      int    `json:"additions"`
	Deletions      int    `json:"deletions"`
}

// WorkingTreeStatus aggregates current branch and changed files for the Changes tab.
type WorkingTreeStatus struct {
	Branch   string       `json:"branch"`
	Upstream string       `json:"upstream"`
	Ahead    int          `json:"ahead"`
	Behind   int          `json:"behind"`
	Files    []FileChange `json:"files"`
}

// DiffLine is one line inside a unified diff hunk.
type DiffLine struct {
	Kind    string `json:"kind"` // context | add | del | meta
	OldLine int    `json:"oldLine"`
	NewLine int    `json:"newLine"`
	Content string `json:"content"`
}

// DiffHunk is one hunk in a unified diff.
type DiffHunk struct {
	Header   string     `json:"header"`
	OldStart int        `json:"oldStart"`
	OldLines int        `json:"oldLines"`
	NewStart int        `json:"newStart"`
	NewLines int        `json:"newLines"`
	Lines    []DiffLine `json:"lines"`
}

// FileDiff holds parsed unified diff hunks for a single file.
type FileDiff struct {
	Path      string     `json:"path"`
	OldPath   string     `json:"oldPath"`
	Status    string     `json:"status"` // M | A | D | R
	Binary    bool       `json:"binary"`
	Truncated bool       `json:"truncated"`
	Additions int        `json:"additions"`
	Deletions int        `json:"deletions"`
	Hunks     []DiffHunk `json:"hunks"`
}

// StashEntry represents one entry in git stash list.
type StashEntry struct {
	Ref     string `json:"ref"`
	Message string `json:"message"`
	Date    string `json:"date"`
}

// CommitSummary represents one row in the commit history log.
type CommitSummary struct {
	SHA          string   `json:"sha"`
	ShortSHA     string   `json:"shortSha"`
	Parents      []string `json:"parents"`
	AuthorName   string   `json:"authorName"`
	AuthorEmail  string   `json:"authorEmail"`
	AuthorDate   string   `json:"authorDate"`
	RelativeDate string   `json:"relativeDate"`
	Subject      string   `json:"subject"`
	Body         string   `json:"body"`
	Refs         []string `json:"refs"`
}

// CommitFileStat summarizes per-file line stats in a commit or ref comparison.
type CommitFileStat struct {
	Path      string `json:"path"`
	OldPath   string `json:"oldPath"`
	Status    string `json:"status"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
}

// CommitDetail includes full metadata, stats, and parsed per-file diffs for one commit.
type CommitDetail struct {
	Commit       CommitSummary    `json:"commit"`
	Additions    int              `json:"additions"`
	Deletions    int              `json:"deletions"`
	FilesChanged int              `json:"filesChanged"`
	Files        []CommitFileStat `json:"files"`
	Diffs        []FileDiff       `json:"diffs"`
}

// TreeEntry describes one directory or file in the GitHub-like code browser.
type TreeEntry struct {
	Name              string `json:"name"`
	Path              string `json:"path"`
	Type              string `json:"type"` // dir | file
	Size              int64  `json:"size"`
	LastCommitSHA     string `json:"lastCommitSha"`
	LastCommitMessage string `json:"lastCommitMessage"`
	LastCommitDate    string `json:"lastCommitDate"`
}

// FileContent holds file content for the GitHub-like code viewer.
type FileContent struct {
	Path      string             `json:"path"`
	Ref       string             `json:"ref"`
	Content   string             `json:"content"`
	Binary    bool               `json:"binary"`
	Truncated bool               `json:"truncated"`
	Size      int64              `json:"size"`
	LineCount int                `json:"lineCount"`
	Table     *tabular.TableData `json:"table,omitempty"`
}

// CompareResult compares baseRef...headRef like GitHub's Compare view.
type CompareResult struct {
	BaseRef      string           `json:"baseRef"`
	HeadRef      string           `json:"headRef"`
	Ahead        int              `json:"ahead"`
	Behind       int              `json:"behind"`
	Commits      []CommitSummary  `json:"commits"`
	Files        []CommitFileStat `json:"files"`
	Diffs        []FileDiff       `json:"diffs"`
	Additions    int              `json:"additions"`
	Deletions    int              `json:"deletions"`
	FilesChanged int              `json:"filesChanged"`
}

// GitOpResult summarizes output from fetch, pull, push, commit, or merge operations.
type GitOpResult struct {
	Success bool   `json:"success"`
	Summary string `json:"summary"`
	Output  string `json:"output"`
}

// GitHubRepoInfo contains repository metadata returned by gh repo view.
type GitHubRepoInfo struct {
	NameWithOwner    string `json:"nameWithOwner"`
	Description      string `json:"description"`
	URL              string `json:"url"`
	IsPrivate        bool   `json:"isPrivate"`
	DefaultBranch    string `json:"defaultBranch"`
	StargazerCount   int    `json:"stargazerCount"`
	ForkCount        int    `json:"forkCount"`
	ViewerPermission string `json:"viewerPermission"`
}

// GitHubStatus reports gh CLI installation, authentication, and linked repo metadata.
type GitHubStatus struct {
	GHInstalled   bool            `json:"ghInstalled"`
	GHVersion     string          `json:"ghVersion"`
	Authenticated bool            `json:"authenticated"`
	Username      string          `json:"username"`
	Host          string          `json:"host"`
	HasRemote     bool            `json:"hasRemote"`
	Owner         string          `json:"owner"`
	RepoName      string          `json:"repoName"`
	RepoURL       string          `json:"repoUrl"`
	Repo          *GitHubRepoInfo `json:"repo,omitempty"`
	AuthMessage   string          `json:"authMessage,omitempty"`
	Error         string          `json:"error,omitempty"`
}

// PullRequestSummary represents one GitHub PR in the list view.
type PullRequestSummary struct {
	Number         int      `json:"number"`
	Title          string   `json:"title"`
	State          string   `json:"state"` // OPEN | CLOSED | MERGED
	IsDraft        bool     `json:"isDraft"`
	Author         string   `json:"author"`
	HeadRefName    string   `json:"headRefName"`
	BaseRefName    string   `json:"baseRefName"`
	Additions      int      `json:"additions"`
	Deletions      int      `json:"deletions"`
	ChangedFiles   int      `json:"changedFiles"`
	ReviewDecision string   `json:"reviewDecision"`
	ChecksState    string   `json:"checksState"` // SUCCESS | FAILURE | PENDING | NONE
	Labels         []string `json:"labels"`
	CreatedAt      string   `json:"createdAt"`
	UpdatedAt      string   `json:"updatedAt"`
	URL            string   `json:"url"`
}

// PRReview represents one review on a pull request.
type PRReview struct {
	Author      string `json:"author"`
	State       string `json:"state"` // APPROVED | CHANGES_REQUESTED | COMMENTED | DISMISSED
	Body        string `json:"body"`
	SubmittedAt string `json:"submittedAt"`
}

// PRCheck represents one CI status check on a pull request.
type PRCheck struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	URL        string `json:"url"`
}

// PRComment represents one issue/PR conversation comment.
type PRComment struct {
	Author    string `json:"author"`
	Body      string `json:"body"`
	CreatedAt string `json:"createdAt"`
	URL       string `json:"url"`
}

// PullRequestDetail contains full PR conversation, reviews, checks, and parsed file diffs.
type PullRequestDetail struct {
	PR        PullRequestSummary `json:"pr"`
	Body      string             `json:"body"`
	Mergeable string             `json:"mergeable"`
	Reviews   []PRReview         `json:"reviews"`
	Checks    []PRCheck          `json:"checks"`
	Comments  []PRComment        `json:"comments"`
	Diffs     []FileDiff         `json:"diffs"`
}

// CreatePRInput configures opening a new GitHub pull request.
type CreatePRInput struct {
	Title      string `json:"title"`
	Body       string `json:"body"`
	BaseBranch string `json:"baseBranch"`
	HeadBranch string `json:"headBranch"`
	Draft      bool   `json:"draft"`
	AutoPush   bool   `json:"autoPush"`
}

// GitHubIssueSummary represents one GitHub issue in the list view.
type GitHubIssueSummary struct {
	Number       int      `json:"number"`
	Title        string   `json:"title"`
	State        string   `json:"state"` // OPEN | CLOSED
	Author       string   `json:"author"`
	Labels       []string `json:"labels"`
	Assignees    []string `json:"assignees"`
	CommentCount int      `json:"commentCount"`
	CreatedAt    string   `json:"createdAt"`
	UpdatedAt    string   `json:"updatedAt"`
	URL          string   `json:"url"`
}

// GitHubIssueDetail contains full issue body and conversation comments.
type GitHubIssueDetail struct {
	Issue    GitHubIssueSummary `json:"issue"`
	Body     string             `json:"body"`
	Comments []PRComment        `json:"comments"`
}

// WorkflowRun represents one GitHub Actions workflow run.
type WorkflowRun struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	DisplayTitle string `json:"displayTitle"`
	WorkflowName string `json:"workflowName"`
	Status       string `json:"status"`     // queued | in_progress | completed
	Conclusion   string `json:"conclusion"` // success | failure | cancelled | skipped | ...
	HeadBranch   string `json:"headBranch"`
	HeadSHA      string `json:"headSha"`
	Event        string `json:"event"`
	CreatedAt    string `json:"createdAt"`
	UpdatedAt    string `json:"updatedAt"`
	URL          string `json:"url"`
}

// GitHubRelease represents one GitHub release.
type GitHubRelease struct {
	TagName      string `json:"tagName"`
	Name         string `json:"name"`
	IsDraft      bool   `json:"isDraft"`
	IsPrerelease bool   `json:"isPrerelease"`
	IsLatest     bool   `json:"isLatest"`
	PublishedAt  string `json:"publishedAt"`
	URL          string `json:"url"`
}
