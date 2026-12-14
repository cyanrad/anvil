package git

import (
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

var ghAccountRegex = regexp.MustCompile(`Logged in to ([^\s]+) account ([^\s]+)`)

// detectGitHubRemote inspects only `git remote -v` (fast, no status/worktree overhead).
func detectGitHubRemote(targetDir string) (owner, repo, webURL string, ok bool) {
	res, err := runGitReadOnly(targetDir, defaultGitTimeout, "remote", "-v")
	if err != nil {
		return "", "", "", false
	}
	for _, r := range parseRemotes(res.stdout) {
		if r.IsGitHub {
			if !ok || r.Name == "origin" {
				ok = true
				owner = r.GitHubOwner
				repo = r.GitHubRepo
				webURL = r.WebURL
			}
		}
	}
	return owner, repo, webURL, ok
}

// GetGitHubStatus checks gh CLI availability, auth state, and GitHub repository metadata for the project.
func (s *Service) GetGitHubStatus(projectID, workDir string) (GitHubStatus, error) {
	_, targetDir, err := s.resolveWorkDir(projectID, workDir)
	if err != nil {
		return GitHubStatus{Error: err.Error()}, nil
	}

	cacheKey := strings.ToLower(cleanAbsPath(targetDir))
	s.ghCacheMu.Lock()
	if cached, ok := s.ghCache[cacheKey]; ok && time.Now().Before(cached.expiresAt) {
		s.ghCacheMu.Unlock()
		return cached.status, nil
	}
	s.ghCacheMu.Unlock()

	status := GitHubStatus{}
	if _, lookErr := exec.LookPath("gh"); lookErr != nil {
		status.GHInstalled = false
		status.AuthMessage = "GitHub CLI (gh) is not installed on PATH."
		return status, nil
	}
	status.GHInstalled = true

	owner, repoName, repoURL, hasRemote := detectGitHubRemote(targetDir)
	if hasRemote {
		status.HasRemote = true
		status.Owner = owner
		status.RepoName = repoName
		status.RepoURL = repoURL
	}

	var (
		wg       sync.WaitGroup
		authOut  string
		authErr  error
		repoRes  cmdResult
		repoErr  error
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		if res, e := runGH(targetDir, defaultGHTimeout, "--version"); e == nil {
			lines := strings.Split(strings.TrimSpace(res.stdout), "\n")
			if len(lines) > 0 {
				status.GHVersion = strings.TrimSpace(lines[0])
			}
		}
	}()
	go func() {
		defer wg.Done()
		res, e := runGH(targetDir, defaultGHTimeout, "auth", "status")
		authOut = strings.TrimSpace(res.stdout + "\n" + res.stderr)
		authErr = e
	}()
	if hasRemote {
		wg.Add(1)
		go func() {
			defer wg.Done()
			repoRes, repoErr = runGH(
				targetDir,
				defaultGHTimeout,
				"repo", "view", owner+"/"+repoName,
				"--json", "nameWithOwner,description,url,isPrivate,defaultBranchRef,stargazerCount,forkCount,viewerPermission",
			)
		}()
	}
	wg.Wait()

	if authErr == nil {
		status.Authenticated = true
		if m := ghAccountRegex.FindStringSubmatch(authOut); len(m) == 3 {
			status.Host = m[1]
			status.Username = m[2]
		}
	} else {
		status.Authenticated = false
		status.AuthMessage = strings.TrimSpace(authOut)
	}

	if status.Authenticated && hasRemote {
		if repoErr == nil {
			var raw struct {
				NameWithOwner    string `json:"nameWithOwner"`
				Description      string `json:"description"`
				URL              string `json:"url"`
				IsPrivate        bool   `json:"isPrivate"`
				DefaultBranchRef struct {
					Name string `json:"name"`
				} `json:"defaultBranchRef"`
				StargazerCount   int    `json:"stargazerCount"`
				ForkCount        int    `json:"forkCount"`
				ViewerPermission string `json:"viewerPermission"`
			}
			if jErr := json.Unmarshal([]byte(repoRes.stdout), &raw); jErr == nil {
				status.Repo = &GitHubRepoInfo{
					NameWithOwner:    raw.NameWithOwner,
					Description:      raw.Description,
					URL:              raw.URL,
					IsPrivate:        raw.IsPrivate,
					DefaultBranch:    raw.DefaultBranchRef.Name,
					StargazerCount:   raw.StargazerCount,
					ForkCount:        raw.ForkCount,
					ViewerPermission: raw.ViewerPermission,
				}
			}
		} else {
			status.Error = repoErr.Error()
		}
	}

	s.ghCacheMu.Lock()
	s.ghCache[cacheKey] = cachedGHStatus{status: status, expiresAt: time.Now().Add(ghStatusCacheTTL)}
	s.ghCacheMu.Unlock()

	return status, nil
}

// CreateGitHubRepo creates a new GitHub repository from the local git repo, links origin, and pushes.
func (s *Service) CreateGitHubRepo(projectID, workDir, name, description string, private bool) (GitOpResult, error) {
	_, targetDir, err := s.resolveWorkDir(projectID, workDir)
	if err != nil {
		return GitOpResult{}, err
	}
	repoName := strings.TrimSpace(name)
	if repoName == "" {
		return GitOpResult{}, errors.New("repository name is required")
	}
	vis := "--public"
	if private {
		vis = "--private"
	}
	args := []string{"repo", "create", repoName, vis, "--source=.", "--remote=origin"}
	if desc := strings.TrimSpace(description); desc != "" {
		args = append(args, "--description", desc)
	}
	// Only add --push if there is at least one commit.
	if _, headErr := runGitReadOnly(targetDir, defaultGitTimeout, "rev-parse", "--verify", "HEAD"); headErr == nil {
		args = append(args, "--push")
	}

	res, err := runGH(targetDir, networkGitTimeout, args...)
	out := strings.TrimSpace(res.stdout + "\n" + res.stderr)
	if err != nil {
		return GitOpResult{Success: false, Summary: "Failed to create GitHub repo", Output: out}, err
	}
	s.invalidateGitHubCache()
	return GitOpResult{Success: true, Summary: fmt.Sprintf("Created GitHub repo %s", repoName), Output: out}, nil
}

func (s *Service) githubRepoSlug(projectID, workDir string) (targetDir, slug string, err error) {
	_, targetDir, err = s.resolveWorkDir(projectID, workDir)
	if err != nil {
		return "", "", err
	}
	owner, repoName, _, ok := detectGitHubRemote(targetDir)
	if !ok {
		return targetDir, "", errors.New("no GitHub remote configured for this repository")
	}
	return targetDir, owner + "/" + repoName, nil
}

// ListPullRequests lists GitHub pull requests for the repository.
func (s *Service) ListPullRequests(projectID, workDir, state string) ([]PullRequestSummary, error) {
	targetDir, slug, err := s.githubRepoSlug(projectID, workDir)
	if err != nil {
		return nil, err
	}
	st := strings.ToLower(strings.TrimSpace(state))
	if st == "" {
		st = "open"
	}

	res, err := runGH(
		targetDir,
		defaultGHTimeout,
		"pr", "list",
		"-R", slug,
		"--state", st,
		"--limit", "40",
		"--json", "number,title,state,isDraft,author,headRefName,baseRefName,additions,deletions,changedFiles,reviewDecision,statusCheckRollup,labels,createdAt,updatedAt,url",
	)
	if err != nil {
		return nil, err
	}

	var rawList []rawPullRequest
	if err := json.Unmarshal([]byte(res.stdout), &rawList); err != nil {
		return nil, fmt.Errorf("parse pull requests: %w", err)
	}
	out := make([]PullRequestSummary, 0, len(rawList))
	for _, r := range rawList {
		out = append(out, r.toSummary())
	}
	return out, nil
}

type rawPullRequest struct {
	Number         int    `json:"number"`
	Title          string `json:"title"`
	State          string `json:"state"`
	IsDraft        bool   `json:"isDraft"`
	Body           string `json:"body"`
	Mergeable      string `json:"mergeable"`
	Author         struct {
		Login string `json:"login"`
	} `json:"author"`
	HeadRefName       string `json:"headRefName"`
	BaseRefName       string `json:"baseRefName"`
	Additions         int    `json:"additions"`
	Deletions         int    `json:"deletions"`
	ChangedFiles      int    `json:"changedFiles"`
	ReviewDecision    string `json:"reviewDecision"`
	StatusCheckRollup []struct {
		Name       string `json:"name"`
		Context    string `json:"context"`
		Status     string `json:"status"`
		State      string `json:"state"`
		Conclusion string `json:"conclusion"`
		DetailsURL string `json:"detailsUrl"`
		TargetURL  string `json:"targetUrl"`
	} `json:"statusCheckRollup"`
	Labels []struct {
		Name string `json:"name"`
	} `json:"labels"`
	Reviews []struct {
		Author struct {
			Login string `json:"login"`
		} `json:"author"`
		State       string `json:"state"`
		Body        string `json:"body"`
		SubmittedAt string `json:"submittedAt"`
	} `json:"reviews"`
	Comments []struct {
		Author struct {
			Login string `json:"login"`
		} `json:"author"`
		Body      string `json:"body"`
		CreatedAt string `json:"createdAt"`
		URL       string `json:"url"`
	} `json:"comments"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
	URL       string `json:"url"`
}

func (r rawPullRequest) toSummary() PullRequestSummary {
	labels := make([]string, 0, len(r.Labels))
	for _, l := range r.Labels {
		if l.Name != "" {
			labels = append(labels, l.Name)
		}
	}
	checksState := "NONE"
	if len(r.StatusCheckRollup) > 0 {
		hasFail := false
		hasPending := false
		for _, c := range r.StatusCheckRollup {
			concl := strings.ToUpper(strings.TrimSpace(c.Conclusion))
			st := strings.ToUpper(strings.TrimSpace(c.Status))
			if st == "" {
				st = strings.ToUpper(strings.TrimSpace(c.State))
			}
			switch {
			case concl == "FAILURE" || concl == "TIMED_OUT" || concl == "CANCELLED" || concl == "ACTION_REQUIRED" || st == "FAILURE" || st == "ERROR":
				hasFail = true
			case st == "QUEUED" || st == "IN_PROGRESS" || st == "PENDING" || st == "EXPECTED":
				hasPending = true
			}
		}
		switch {
		case hasFail:
			checksState = "FAILURE"
		case hasPending:
			checksState = "PENDING"
		default:
			checksState = "SUCCESS"
		}
	}
	return PullRequestSummary{
		Number:         r.Number,
		Title:          r.Title,
		State:          r.State,
		IsDraft:        r.IsDraft,
		Author:         r.Author.Login,
		HeadRefName:    r.HeadRefName,
		BaseRefName:    r.BaseRefName,
		Additions:      r.Additions,
		Deletions:      r.Deletions,
		ChangedFiles:   r.ChangedFiles,
		ReviewDecision: r.ReviewDecision,
		ChecksState:    checksState,
		Labels:         labels,
		CreatedAt:      r.CreatedAt,
		UpdatedAt:      r.UpdatedAt,
		URL:            r.URL,
	}
}

// GetPullRequestDetail fetches full PR details, checks, reviews, comments, and parsed diff hunks.
func (s *Service) GetPullRequestDetail(projectID, workDir string, number int) (PullRequestDetail, error) {
	targetDir, slug, err := s.githubRepoSlug(projectID, workDir)
	if err != nil {
		return PullRequestDetail{}, err
	}
	if number <= 0 {
		return PullRequestDetail{}, errors.New("pull request number is required")
	}

	numStr := strconv.Itoa(number)
	var (
		wg      sync.WaitGroup
		viewRes cmdResult
		viewErr error
		diffRes cmdResult
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		viewRes, viewErr = runGH(
			targetDir,
			defaultGHTimeout,
			"pr", "view", numStr,
			"-R", slug,
			"--json", "number,title,state,isDraft,body,mergeable,author,headRefName,baseRefName,additions,deletions,changedFiles,reviewDecision,statusCheckRollup,labels,reviews,comments,createdAt,updatedAt,url",
		)
	}()
	go func() {
		defer wg.Done()
		diffRes, _ = runGH(targetDir, defaultGHTimeout, "pr", "diff", numStr, "-R", slug, "--color=never")
	}()
	wg.Wait()

	if viewErr != nil {
		return PullRequestDetail{}, viewErr
	}

	var raw rawPullRequest
	if err := json.Unmarshal([]byte(viewRes.stdout), &raw); err != nil {
		return PullRequestDetail{}, fmt.Errorf("parse pull request detail: %w", err)
	}

	reviews := make([]PRReview, 0, len(raw.Reviews))
	for _, rev := range raw.Reviews {
		reviews = append(reviews, PRReview{
			Author:      rev.Author.Login,
			State:       rev.State,
			Body:        rev.Body,
			SubmittedAt: rev.SubmittedAt,
		})
	}
	checks := make([]PRCheck, 0, len(raw.StatusCheckRollup))
	for _, c := range raw.StatusCheckRollup {
		name := c.Name
		if name == "" {
			name = c.Context
		}
		st := c.Status
		if st == "" {
			st = c.State
		}
		u := c.DetailsURL
		if u == "" {
			u = c.TargetURL
		}
		checks = append(checks, PRCheck{
			Name:       name,
			Status:     st,
			Conclusion: c.Conclusion,
			URL:        u,
		})
	}
	comments := make([]PRComment, 0, len(raw.Comments))
	for _, c := range raw.Comments {
		comments = append(comments, PRComment{
			Author:    c.Author.Login,
			Body:      c.Body,
			CreatedAt: c.CreatedAt,
			URL:       c.URL,
		})
	}

	rawDiff := diffRes.stdout
	if len(rawDiff) > maxDiffOutputBytes {
		rawDiff = rawDiff[:maxDiffOutputBytes]
	}

	return PullRequestDetail{
		PR:        raw.toSummary(),
		Body:      raw.Body,
		Mergeable: raw.Mergeable,
		Reviews:   reviews,
		Checks:    checks,
		Comments:  comments,
		Diffs:     ParseUnifiedDiff(rawDiff),
	}, nil
}

// CreatePullRequest optionally pushes the head branch and creates a GitHub PR.
func (s *Service) CreatePullRequest(projectID, workDir string, input CreatePRInput) (PullRequestSummary, error) {
	targetDir, slug, err := s.githubRepoSlug(projectID, workDir)
	if err != nil {
		return PullRequestSummary{}, err
	}
	title := strings.TrimSpace(input.Title)
	if title == "" {
		return PullRequestSummary{}, errors.New("pull request title is required")
	}

	head := strings.TrimSpace(input.HeadBranch)
	if head == "" {
		if res, bErr := runGitReadOnly(targetDir, defaultGitTimeout, "symbolic-ref", "--short", "HEAD"); bErr == nil {
			head = strings.TrimSpace(res.stdout)
		}
	}
	if input.AutoPush && head != "" {
		if _, pErr := s.Push(projectID, workDir, "", head, true, false); pErr != nil {
			return PullRequestSummary{}, fmt.Errorf("push branch before creating PR: %w", pErr)
		}
	}

	args := []string{"pr", "create", "-R", slug, "--title", title, "--body", input.Body}
	if base := strings.TrimSpace(input.BaseBranch); base != "" {
		args = append(args, "--base", base)
	}
	if head != "" {
		args = append(args, "--head", head)
	}
	if input.Draft {
		args = append(args, "--draft")
	}

	res, err := runGH(targetDir, networkGitTimeout, args...)
	if err != nil {
		return PullRequestSummary{}, err
	}
	prURL := strings.TrimSpace(res.stdout)
	// Fetch structured PR metadata for the newly created PR URL.
	if prURL != "" {
		viewRes, vErr := runGH(
			targetDir,
			defaultGHTimeout,
			"pr", "view", prURL,
			"--json", "number,title,state,isDraft,author,headRefName,baseRefName,additions,deletions,changedFiles,reviewDecision,statusCheckRollup,labels,createdAt,updatedAt,url",
		)
		if vErr == nil {
			var raw rawPullRequest
			if jErr := json.Unmarshal([]byte(viewRes.stdout), &raw); jErr == nil {
				return raw.toSummary(), nil
			}
		}
	}
	return PullRequestSummary{
		Title:       title,
		State:       "OPEN",
		IsDraft:     input.Draft,
		HeadRefName: head,
		BaseRefName: input.BaseBranch,
		URL:         prURL,
		Labels:      []string{},
	}, nil
}

// MergePullRequest merges a GitHub pull request using merge, squash, or rebase.
func (s *Service) MergePullRequest(projectID, workDir string, number int, method string, deleteBranch bool) (GitOpResult, error) {
	targetDir, slug, err := s.githubRepoSlug(projectID, workDir)
	if err != nil {
		return GitOpResult{}, err
	}
	flag := "--merge"
	switch strings.ToLower(strings.TrimSpace(method)) {
	case "squash":
		flag = "--squash"
	case "rebase":
		flag = "--rebase"
	}
	args := []string{"pr", "merge", strconv.Itoa(number), "-R", slug, flag}
	if deleteBranch {
		args = append(args, "--delete-branch")
	}
	res, err := runGH(targetDir, networkGitTimeout, args...)
	out := strings.TrimSpace(res.stdout + "\n" + res.stderr)
	if err != nil {
		return GitOpResult{Success: false, Summary: fmt.Sprintf("Merge PR #%d failed", number), Output: out}, err
	}
	return GitOpResult{Success: true, Summary: fmt.Sprintf("Merged PR #%d", number), Output: out}, nil
}

// ClosePullRequest closes an open pull request.
func (s *Service) ClosePullRequest(projectID, workDir string, number int) (GitOpResult, error) {
	targetDir, slug, err := s.githubRepoSlug(projectID, workDir)
	if err != nil {
		return GitOpResult{}, err
	}
	res, err := runGH(targetDir, defaultGHTimeout, "pr", "close", strconv.Itoa(number), "-R", slug)
	out := strings.TrimSpace(res.stdout + "\n" + res.stderr)
	if err != nil {
		return GitOpResult{Success: false, Summary: "Close PR failed", Output: out}, err
	}
	return GitOpResult{Success: true, Summary: fmt.Sprintf("Closed PR #%d", number), Output: out}, nil
}

// ReopenPullRequest reopens a closed pull request.
func (s *Service) ReopenPullRequest(projectID, workDir string, number int) (GitOpResult, error) {
	targetDir, slug, err := s.githubRepoSlug(projectID, workDir)
	if err != nil {
		return GitOpResult{}, err
	}
	res, err := runGH(targetDir, defaultGHTimeout, "pr", "reopen", strconv.Itoa(number), "-R", slug)
	out := strings.TrimSpace(res.stdout + "\n" + res.stderr)
	if err != nil {
		return GitOpResult{Success: false, Summary: "Reopen PR failed", Output: out}, err
	}
	return GitOpResult{Success: true, Summary: fmt.Sprintf("Reopened PR #%d", number), Output: out}, nil
}

// CommentPullRequest adds a conversation comment to a pull request.
func (s *Service) CommentPullRequest(projectID, workDir string, number int, body string) (GitOpResult, error) {
	targetDir, slug, err := s.githubRepoSlug(projectID, workDir)
	if err != nil {
		return GitOpResult{}, err
	}
	text := strings.TrimSpace(body)
	if text == "" {
		return GitOpResult{}, errors.New("comment body is required")
	}
	res, err := runGH(targetDir, defaultGHTimeout, "pr", "comment", strconv.Itoa(number), "-R", slug, "--body", text)
	out := strings.TrimSpace(res.stdout + "\n" + res.stderr)
	if err != nil {
		return GitOpResult{Success: false, Summary: "Comment failed", Output: out}, err
	}
	return GitOpResult{Success: true, Summary: fmt.Sprintf("Commented on PR #%d", number), Output: out}, nil
}

// CheckoutPullRequest checks out a GitHub PR branch into the active workDir.
func (s *Service) CheckoutPullRequest(projectID, workDir string, number int) (GitOpResult, error) {
	targetDir, slug, err := s.githubRepoSlug(projectID, workDir)
	if err != nil {
		return GitOpResult{}, err
	}
	res, err := runGH(targetDir, networkGitTimeout, "pr", "checkout", strconv.Itoa(number), "-R", slug)
	out := strings.TrimSpace(res.stdout + "\n" + res.stderr)
	if err != nil {
		return GitOpResult{Success: false, Summary: "Checkout PR failed", Output: out}, err
	}
	return GitOpResult{Success: true, Summary: fmt.Sprintf("Checked out PR #%d", number), Output: out}, nil
}

type rawGitHubIssue struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	State  string `json:"state"`
	Body   string `json:"body"`
	Author struct {
		Login string `json:"login"`
	} `json:"author"`
	Labels []struct {
		Name string `json:"name"`
	} `json:"labels"`
	Assignees []struct {
		Login string `json:"login"`
	} `json:"assignees"`
	Comments []struct {
		Author struct {
			Login string `json:"login"`
		} `json:"author"`
		Body      string `json:"body"`
		CreatedAt string `json:"createdAt"`
		URL       string `json:"url"`
	} `json:"comments"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
	URL       string `json:"url"`
}

func (r rawGitHubIssue) toSummary() GitHubIssueSummary {
	labels := make([]string, 0, len(r.Labels))
	for _, l := range r.Labels {
		if l.Name != "" {
			labels = append(labels, l.Name)
		}
	}
	assignees := make([]string, 0, len(r.Assignees))
	for _, a := range r.Assignees {
		if a.Login != "" {
			assignees = append(assignees, a.Login)
		}
	}
	return GitHubIssueSummary{
		Number:       r.Number,
		Title:        r.Title,
		State:        r.State,
		Author:       r.Author.Login,
		Labels:       labels,
		Assignees:    assignees,
		CommentCount: len(r.Comments),
		CreatedAt:    r.CreatedAt,
		UpdatedAt:    r.UpdatedAt,
		URL:          r.URL,
	}
}

// ListGitHubIssues lists GitHub issues for the repository.
func (s *Service) ListGitHubIssues(projectID, workDir, state string) ([]GitHubIssueSummary, error) {
	targetDir, slug, err := s.githubRepoSlug(projectID, workDir)
	if err != nil {
		return nil, err
	}
	st := strings.ToLower(strings.TrimSpace(state))
	if st == "" {
		st = "open"
	}
	res, err := runGH(
		targetDir,
		defaultGHTimeout,
		"issue", "list",
		"-R", slug,
		"--state", st,
		"--limit", "50",
		"--json", "number,title,state,author,labels,assignees,comments,createdAt,updatedAt,url",
	)
	if err != nil {
		return nil, err
	}
	var rawList []rawGitHubIssue
	if err := json.Unmarshal([]byte(res.stdout), &rawList); err != nil {
		return nil, fmt.Errorf("parse issues: %w", err)
	}
	out := make([]GitHubIssueSummary, 0, len(rawList))
	for _, r := range rawList {
		out = append(out, r.toSummary())
	}
	return out, nil
}

// GetGitHubIssueDetail fetches full issue description and comments.
func (s *Service) GetGitHubIssueDetail(projectID, workDir string, number int) (GitHubIssueDetail, error) {
	targetDir, slug, err := s.githubRepoSlug(projectID, workDir)
	if err != nil {
		return GitHubIssueDetail{}, err
	}
	res, err := runGH(
		targetDir,
		defaultGHTimeout,
		"issue", "view", strconv.Itoa(number),
		"-R", slug,
		"--json", "number,title,state,body,author,labels,assignees,comments,createdAt,updatedAt,url",
	)
	if err != nil {
		return GitHubIssueDetail{}, err
	}
	var raw rawGitHubIssue
	if err := json.Unmarshal([]byte(res.stdout), &raw); err != nil {
		return GitHubIssueDetail{}, fmt.Errorf("parse issue detail: %w", err)
	}
	comments := make([]PRComment, 0, len(raw.Comments))
	for _, c := range raw.Comments {
		comments = append(comments, PRComment{
			Author:    c.Author.Login,
			Body:      c.Body,
			CreatedAt: c.CreatedAt,
			URL:       c.URL,
		})
	}
	return GitHubIssueDetail{
		Issue:    raw.toSummary(),
		Body:     raw.Body,
		Comments: comments,
	}, nil
}

// CreateGitHubIssue opens a new issue on GitHub.
func (s *Service) CreateGitHubIssue(projectID, workDir, title, body string, labels []string) (GitHubIssueSummary, error) {
	targetDir, slug, err := s.githubRepoSlug(projectID, workDir)
	if err != nil {
		return GitHubIssueSummary{}, err
	}
	t := strings.TrimSpace(title)
	if t == "" {
		return GitHubIssueSummary{}, errors.New("issue title is required")
	}
	args := []string{"issue", "create", "-R", slug, "--title", t, "--body", body}
	for _, l := range labels {
		if trimmed := strings.TrimSpace(l); trimmed != "" {
			args = append(args, "--label", trimmed)
		}
	}
	res, err := runGH(targetDir, defaultGHTimeout, args...)
	if err != nil {
		return GitHubIssueSummary{}, err
	}
	issueURL := strings.TrimSpace(res.stdout)
	if issueURL != "" {
		if viewRes, vErr := runGH(targetDir, defaultGHTimeout, "issue", "view", issueURL, "--json", "number,title,state,author,labels,assignees,comments,createdAt,updatedAt,url"); vErr == nil {
			var raw rawGitHubIssue
			if jErr := json.Unmarshal([]byte(viewRes.stdout), &raw); jErr == nil {
				return raw.toSummary(), nil
			}
		}
	}
	return GitHubIssueSummary{
		Title:     t,
		State:     "OPEN",
		Labels:    labels,
		Assignees: []string{},
		URL:       issueURL,
	}, nil
}

// CommentGitHubIssue adds a comment to a GitHub issue.
func (s *Service) CommentGitHubIssue(projectID, workDir string, number int, body string) (GitOpResult, error) {
	targetDir, slug, err := s.githubRepoSlug(projectID, workDir)
	if err != nil {
		return GitOpResult{}, err
	}
	text := strings.TrimSpace(body)
	if text == "" {
		return GitOpResult{}, errors.New("comment body is required")
	}
	res, err := runGH(targetDir, defaultGHTimeout, "issue", "comment", strconv.Itoa(number), "-R", slug, "--body", text)
	out := strings.TrimSpace(res.stdout + "\n" + res.stderr)
	if err != nil {
		return GitOpResult{Success: false, Summary: "Comment failed", Output: out}, err
	}
	return GitOpResult{Success: true, Summary: fmt.Sprintf("Commented on issue #%d", number), Output: out}, nil
}

// SetGitHubIssueState closes or reopens a GitHub issue.
func (s *Service) SetGitHubIssueState(projectID, workDir string, number int, state string) (GitOpResult, error) {
	targetDir, slug, err := s.githubRepoSlug(projectID, workDir)
	if err != nil {
		return GitOpResult{}, err
	}
	verb := "close"
	if strings.EqualFold(strings.TrimSpace(state), "open") || strings.EqualFold(strings.TrimSpace(state), "reopen") {
		verb = "reopen"
	}
	res, err := runGH(targetDir, defaultGHTimeout, "issue", verb, strconv.Itoa(number), "-R", slug)
	out := strings.TrimSpace(res.stdout + "\n" + res.stderr)
	if err != nil {
		return GitOpResult{Success: false, Summary: "Update issue failed", Output: out}, err
	}
	return GitOpResult{Success: true, Summary: fmt.Sprintf("Updated issue #%d", number), Output: out}, nil
}

// ListWorkflowRuns lists recent GitHub Actions runs for the repository.
func (s *Service) ListWorkflowRuns(projectID, workDir, branch string, limit int) ([]WorkflowRun, error) {
	targetDir, slug, err := s.githubRepoSlug(projectID, workDir)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 50 {
		limit = 25
	}
	args := []string{
		"run", "list",
		"-R", slug,
		"--limit", strconv.Itoa(limit),
		"--json", "databaseId,name,displayTitle,workflowName,status,conclusion,headBranch,headSha,event,createdAt,updatedAt,url",
	}
	if b := strings.TrimSpace(branch); b != "" {
		args = append(args, "--branch", b)
	}
	res, err := runGH(targetDir, defaultGHTimeout, args...)
	if err != nil {
		return nil, err
	}
	var raw []struct {
		DatabaseID   int64  `json:"databaseId"`
		Name         string `json:"name"`
		DisplayTitle string `json:"displayTitle"`
		WorkflowName string `json:"workflowName"`
		Status       string `json:"status"`
		Conclusion   string `json:"conclusion"`
		HeadBranch   string `json:"headBranch"`
		HeadSHA      string `json:"headSha"`
		Event        string `json:"event"`
		CreatedAt    string `json:"createdAt"`
		UpdatedAt    string `json:"updatedAt"`
		URL          string `json:"url"`
	}
	if err := json.Unmarshal([]byte(res.stdout), &raw); err != nil {
		return nil, fmt.Errorf("parse workflow runs: %w", err)
	}
	out := make([]WorkflowRun, 0, len(raw))
	for _, r := range raw {
		shortSHA := r.HeadSHA
		if len(shortSHA) > 7 {
			shortSHA = shortSHA[:7]
		}
		out = append(out, WorkflowRun{
			ID:           r.DatabaseID,
			Name:         r.Name,
			DisplayTitle: r.DisplayTitle,
			WorkflowName: r.WorkflowName,
			Status:       r.Status,
			Conclusion:   r.Conclusion,
			HeadBranch:   r.HeadBranch,
			HeadSHA:      shortSHA,
			Event:        r.Event,
			CreatedAt:    r.CreatedAt,
			UpdatedAt:    r.UpdatedAt,
			URL:          r.URL,
		})
	}
	return out, nil
}

// RerunWorkflowRun re-triggers a GitHub Actions workflow run (all jobs or failed jobs only).
func (s *Service) RerunWorkflowRun(projectID, workDir string, runID int64, failedOnly bool) (GitOpResult, error) {
	targetDir, slug, err := s.githubRepoSlug(projectID, workDir)
	if err != nil {
		return GitOpResult{}, err
	}
	args := []string{"run", "rerun", strconv.FormatInt(runID, 10), "-R", slug}
	if failedOnly {
		args = append(args, "--failed")
	}
	res, err := runGH(targetDir, defaultGHTimeout, args...)
	out := strings.TrimSpace(res.stdout + "\n" + res.stderr)
	if err != nil {
		return GitOpResult{Success: false, Summary: "Rerun failed", Output: out}, err
	}
	return GitOpResult{Success: true, Summary: fmt.Sprintf("Re-triggered workflow run #%d", runID), Output: out}, nil
}

// ListReleases lists GitHub releases for the repository.
func (s *Service) ListReleases(projectID, workDir string, limit int) ([]GitHubRelease, error) {
	targetDir, slug, err := s.githubRepoSlug(projectID, workDir)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 30 {
		limit = 15
	}
	res, err := runGH(
		targetDir,
		defaultGHTimeout,
		"release", "list",
		"-R", slug,
		"--limit", strconv.Itoa(limit),
		"--json", "tagName,name,isDraft,isPrerelease,isLatest,publishedAt",
	)
	if err != nil {
		return nil, err
	}
	var raw []GitHubRelease
	if err := json.Unmarshal([]byte(res.stdout), &raw); err != nil {
		return nil, fmt.Errorf("parse releases: %w", err)
	}
	for i := range raw {
		raw[i].URL = fmt.Sprintf("https://github.com/%s/releases/tag/%s", slug, raw[i].TagName)
	}
	if raw == nil {
		return []GitHubRelease{}, nil
	}
	return raw, nil
}
