<script lang="ts">
  import { untrack } from 'svelte';
  import { highlightCodeLines } from './codeHighlight.js';
  import {
    AddRemote,
    CheckoutPullRequest,
    ClosePullRequest,
    CommentGitHubIssue,
    CommentPullRequest,
    Commit,
    CompareRefs,
    CreateGitHubIssue,
    CreateGitHubRepo,
    CreatePullRequest,
    CreateWorktree,
    DeleteBranch,
    DiscardFile,
    Fetch,
    GetCommitDetail,
    GetFileDiff,
    GetGitHubIssueDetail,
    GetGitHubStatus,
    GetPullRequestDetail,
    GetRepoFileContent,
    GetRepoInfo,
    GetStatus,
    InitRepo,
    ListBranches,
    ListCommits,
    ListGitHubIssues,
    ListPullRequests,
    ListReleases,
    ListRepoTree,
    ListStashes,
    ListWorkflowRuns,
    ListWorktrees,
    MergePullRequest,
    OpenExternalURL,
    OpenWorktreeFolder,
    Pull,
    Push,
    RemoveWorktree,
    ReopenPullRequest,
    RerunWorkflowRun,
    SetGitHubIssueState,
    StageFiles,
    StashDrop,
    StashPop,
    StashSave,
    UnstageFiles,
  } from '../bindings/steel/internal/git/service.js';
  import type {
    BranchInfo,
    CommitDetail,
    CommitSummary,
    CompareResult,
    FileChange,
    FileContent,
    FileDiff,
    GitHubIssueDetail,
    GitHubIssueSummary,
    GitHubRelease,
    GitHubStatus,
    PullRequestDetail,
    PullRequestSummary,
    RepoInfo,
    StashEntry,
    TreeEntry,
    WorkflowRun,
    WorkingTreeStatus,
    WorktreeInfo,
  } from '../bindings/steel/internal/git/models.js';
  import { CreateTicket } from '../bindings/steel/internal/store/store.js';
  import {
    TicketImportance,
    TicketStatus,
    TicketUrgency,
    type Project,
  } from '../bindings/steel/internal/store/models.js';
  import ProjectSelector from './ProjectSelector.svelte';
  import GitBranchSelector from './GitBranchSelector.svelte';
  import GitDiffViewer from './GitDiffViewer.svelte';
  import DataTableViewer from './DataTableViewer.svelte';
  import { renderMarkdown } from './markdown.js';
  import {
    detectTabularFormatFromPath,
    normalizeBackendTableData,
    parseDelimitedText,
    type TabularDataset,
  } from './tabular.js';
  import {
    checksStateMeta,
    fileStatusMeta,
    formatBytes,
    formatCompactTime,
    isSamePath,
    prStateMeta,
    sanitizeBranchInput,
    workflowRunMeta,
  } from './gitMeta.js';

  type GitTab = 'changes' | 'code' | 'commits' | 'worktrees' | 'prs' | 'issues' | 'actions';

  let {
    projects,
    selectedProjectId,
    initialWorkDir = '',
    onSelectProject,
    onStartChatInWorktree,
    onTicketsChanged,
  }: {
    projects: Project[];
    selectedProjectId: string | null;
    initialWorkDir?: string;
    onSelectProject: (project: Project) => void;
    onStartChatInWorktree?: (project: Project, workDir: string) => void;
    onTicketsChanged?: () => void;
  } = $props();

  const activeProject = $derived(
    projects.find((p) => p.id === selectedProjectId) ?? projects[0] ?? null,
  );

  let workDir = $state('');
  let tab = $state<GitTab>('changes');
  let gitRevision = $state(0);

  // Core repo & GitHub state
  let repoInfo = $state<RepoInfo | null>(null);
  let ghStatus = $state<GitHubStatus | null>(null);
  let loadingRepo = $state(false);
  let opBusy = $state('');
  let banner = $state<{ tone: 'ok' | 'err'; text: string } | null>(null);
  let bannerTimer: ReturnType<typeof setTimeout> | null = null;

  // Remote setup forms
  let linkRemoteOpen = $state(false);
  let remoteUrlInput = $state('');
  let publishGhOpen = $state(false);
  let publishRepoName = $state('');
  let publishRepoDesc = $state('');
  let publishPrivate = $state(true);

  // Changes tab state
  let wtStatus = $state<WorkingTreeStatus | null>(null);
  let stashes = $state<StashEntry[]>([]);
  let selectedFile = $state<{ path: string; staged: boolean } | null>(null);
  let activeFileDiff = $state<FileDiff | null>(null);
  let loadingDiff = $state(false);
  let commitSummary = $state('');
  let commitDesc = $state('');
  let commitAmend = $state(false);
  let stashMessage = $state('');

  // Code browser tab state
  let codeRef = $state('WORKING_TREE');
  let codePath = $state('');
  let treeEntries = $state<TreeEntry[]>([]);
  let viewingFile = $state<FileContent | null>(null);
  let codeViewMode = $state<'table' | 'raw'>('table');
  let loadingCode = $state(false);
  let codeCopied = $state(false);

  // Commits & Compare tab state
  let commitsMode = $state<'history' | 'compare'>('history');
  let commitsRef = $state('');
  let commits = $state<CommitSummary[]>([]);
  let loadingCommits = $state(false);
  let selectedCommitSha = $state('');
  let commitDetail = $state<CommitDetail | null>(null);
  let loadingCommitDetail = $state(false);
  let compareBase = $state('');
  let compareHead = $state('');
  let compareResult = $state<CompareResult | null>(null);
  let loadingCompare = $state(false);

  // Worktrees & Branches tab state
  let worktrees = $state<WorktreeInfo[]>([]);
  let branches = $state<BranchInfo[]>([]);
  let wtBranchName = $state('');
  let wtCreateNew = $state(true);
  let wtBaseRef = $state('');
  let wtCustomPath = $state('');
  let creatingWorktree = $state(false);

  // Pull Requests tab state
  let prStateFilter = $state<'open' | 'closed' | 'merged' | 'all'>('open');
  let prs = $state<PullRequestSummary[]>([]);
  let loadingPRs = $state(false);
  let selectedPRNumber = $state<number | null>(null);
  let prDetail = $state<PullRequestDetail | null>(null);
  let loadingPRDetail = $state(false);
  let prDetailSubTab = $state<'conversation' | 'files'>('conversation');
  let prCommentDraft = $state('');
  let prMergeMethod = $state<'merge' | 'squash' | 'rebase'>('squash');
  let prDeleteBranch = $state(false);
  let newPROpen = $state(false);
  let newPRTitle = $state('');
  let newPRBody = $state('');
  let newPRBase = $state('');
  let newPRHead = $state('');
  let newPRDraft = $state(false);
  let newPRAutoPush = $state(true);

  // Issues tab state
  let issueStateFilter = $state<'open' | 'closed' | 'all'>('open');
  let issues = $state<GitHubIssueSummary[]>([]);
  let loadingIssues = $state(false);
  let selectedIssueNumber = $state<number | null>(null);
  let issueDetail = $state<GitHubIssueDetail | null>(null);
  let loadingIssueDetail = $state(false);
  let issueCommentDraft = $state('');
  let newIssueOpen = $state(false);
  let newIssueTitle = $state('');
  let newIssueBody = $state('');
  let newIssueLabels = $state('');

  // Actions & Releases tab state
  let workflowRuns = $state<WorkflowRun[]>([]);
  let releases = $state<GitHubRelease[]>([]);
  let loadingActions = $state(false);
  let actionsBranchFilter = $state('');

  const stagedFiles = $derived((wtStatus?.files ?? []).filter((f) => f.staged));
  const unstagedFiles = $derived((wtStatus?.files ?? []).filter((f) => f.unstaged || f.untracked));
  const localBranches = $derived(branches.filter((b) => !b.isRemote));
  const remoteBranches = $derived(branches.filter((b) => b.isRemote));

  const notify = (tone: 'ok' | 'err', text: string): void => {
    banner = { tone, text };
    if (bannerTimer) clearTimeout(bannerTimer);
    bannerTimer = setTimeout(() => {
      banner = null;
    }, tone === 'err' ? 7000 : 4000);
  };

  // Sync incoming worktree selection when navigating here from Home or a chat thread.
  let lastProjectId = '';
  $effect(() => {
    const pid = activeProject?.id ?? '';
    const initWd = initialWorkDir;
    untrack(() => {
      if (pid !== lastProjectId) {
        lastProjectId = pid;
        workDir = initWd;
        resetViewCaches();
        void refreshAll();
      } else if (initWd && !isSamePath(initWd, workDir)) {
        workDir = initWd;
        void refreshAll();
      }
    });
  });

  let refreshSeq = 0;
  let ghStatusPromise: Promise<GitHubStatus | null> | null = null;

  const resetViewCaches = (): void => {
    selectedFile = null;
    activeFileDiff = null;
    codePath = '';
    viewingFile = null;
    selectedCommitSha = '';
    commitDetail = null;
    compareResult = null;
    selectedPRNumber = null;
    prDetail = null;
    selectedIssueNumber = null;
    issueDetail = null;
    prs = [];
    issues = [];
    workflowRuns = [];
    releases = [];
    branches = [];
    worktrees = [];
    compareBase = '';
    compareHead = '';
    ghStatus = null;
    ghStatusPromise = null;
    linkRemoteOpen = false;
    publishGhOpen = false;
    newPROpen = false;
    newIssueOpen = false;
  };

  const ensureGitHubStatus = async (force = false): Promise<GitHubStatus | null> => {
    const proj = activeProject;
    if (!proj) return null;
    if (!force && ghStatus) return ghStatus;
    if (!force && ghStatusPromise) return ghStatusPromise;
    const wd = workDir;
    const seq = refreshSeq;
    const req = GetGitHubStatus(proj.id, wd)
      .then((gh) => {
        if (seq === refreshSeq) {
          ghStatus = gh ?? null;
          if (!compareBase && gh?.repo?.defaultBranch) {
            compareBase = gh.repo.defaultBranch;
          }
        }
        return gh ?? null;
      })
      .catch(() => null)
      .finally(() => {
        if (ghStatusPromise === req) ghStatusPromise = null;
      });
    ghStatusPromise = req;
    return req;
  };

  const refreshChangesOnly = async (): Promise<void> => {
    const proj = activeProject;
    if (!proj) return;
    const wd = workDir;
    const seq = refreshSeq;
    const [info] = await Promise.all([
      GetRepoInfo(proj.id, wd).catch(() => null),
      loadChanges(),
    ]);
    if (seq !== refreshSeq) return;
    if (info) {
      repoInfo = info;
      gitRevision += 1;
    }
  };

  const ensureBranchesLoaded = async (): Promise<void> => {
    const proj = activeProject;
    if (!proj || branches.length > 0) return;
    const wd = workDir;
    const seq = refreshSeq;
    try {
      const brs = (await ListBranches(proj.id, wd)) ?? [];
      if (seq !== refreshSeq) return;
      branches = brs;
      if (!compareBase) {
        const locals = branches.filter((b) => !b.isRemote);
        compareBase =
          ghStatus?.repo?.defaultBranch ||
          (locals.some((b) => b.name === 'main') ? 'main' : locals[0]?.name || '');
      }
    } catch {}
  };

  const refreshAll = async (): Promise<void> => {
    const proj = activeProject;
    if (!proj) {
      repoInfo = null;
      ghStatus = null;
      return;
    }
    const seq = ++refreshSeq;
    const wd = workDir;
    loadingRepo = true;
    try {
      // On the default Changes tab, kick off local status/diff in parallel with GetRepoInfo at t=0.
      // Never invoke GitHub CLI (`gh`) on local git tabs — only when opening PRs/Issues/Actions.
      const changesTask = tab === 'changes' ? loadChanges() : null;
      const info = await GetRepoInfo(proj.id, wd);
      if (seq !== refreshSeq) return;
      repoInfo = info ?? null;
      gitRevision += 1;

      if (info?.isGitRepo) {
        if (!compareHead) {
          compareHead = info.branch || '';
        }

        if (changesTask) {
          await changesTask;
        } else {
          await refreshActiveTab();
        }
      } else {
        ghStatus = null;
        ghStatusPromise = null;
        branches = [];
        worktrees = [];
        wtStatus = null;
      }
    } catch (err) {
      notify('err', err instanceof Error ? err.message : String(err));
    } finally {
      if (seq === refreshSeq) {
        loadingRepo = false;
      }
    }
  };

  const refreshActiveTab = async (): Promise<void> => {
    if (!activeProject || !repoInfo?.isGitRepo) return;
    switch (tab) {
      case 'changes':
        await loadChanges();
        break;
      case 'code':
        void ensureBranchesLoaded();
        await loadCodeTree(codePath);
        break;
      case 'commits':
        void ensureBranchesLoaded();
        if (commitsMode === 'history') {
          await loadCommits(false);
        } else {
          await runCompare();
        }
        break;
      case 'worktrees':
        await loadWorktreesAndBranches();
        break;
      case 'prs':
        await loadPRs();
        break;
      case 'issues':
        await loadIssues();
        break;
      case 'actions':
        await loadActionsAndReleases();
        break;
    }
  };

  const switchTab = (next: GitTab): void => {
    tab = next;
    void refreshActiveTab();
  };

  // --- Top-level git & remote actions ---
  const handleInitRepo = async (): Promise<void> => {
    if (!activeProject || opBusy) return;
    opBusy = 'Initializing repository...';
    try {
      await InitRepo(activeProject.id);
      notify('ok', 'Initialized local git repository');
      await refreshAll();
    } catch (err) {
      notify('err', err instanceof Error ? err.message : String(err));
    } finally {
      opBusy = '';
    }
  };

  const handleFetch = async (): Promise<void> => {
    if (!activeProject || opBusy) return;
    opBusy = 'Fetching...';
    try {
      const res = await Fetch(activeProject.id, workDir, '');
      notify('ok', res.summary || 'Fetched remotes');
      await refreshAll();
    } catch (err) {
      notify('err', err instanceof Error ? err.message : String(err));
    } finally {
      opBusy = '';
    }
  };

  const handlePull = async (): Promise<void> => {
    if (!activeProject || opBusy) return;
    opBusy = 'Pulling...';
    try {
      const res = await Pull(activeProject.id, workDir, repoInfo?.defaultRemote || '', repoInfo?.branch || '');
      notify('ok', res.summary || 'Pulled changes');
      await refreshAll();
    } catch (err) {
      notify('err', err instanceof Error ? err.message : String(err));
    } finally {
      opBusy = '';
    }
  };

  const handlePush = async (forceWithLease = false): Promise<void> => {
    if (!activeProject || opBusy) return;
    opBusy = forceWithLease ? 'Force pushing...' : 'Pushing...';
    try {
      const res = await Push(
        activeProject.id,
        workDir,
        repoInfo?.defaultRemote || 'origin',
        repoInfo?.branch || '',
        false,
        forceWithLease,
      );
      notify('ok', res.summary || 'Pushed branch');
      await refreshAll();
    } catch (err) {
      notify('err', err instanceof Error ? err.message : String(err));
    } finally {
      opBusy = '';
    }
  };

  const handleAddRemote = async (e: Event): Promise<void> => {
    e.preventDefault();
    if (!activeProject || !remoteUrlInput.trim() || opBusy) return;
    opBusy = 'Linking remote...';
    try {
      await AddRemote(activeProject.id, workDir, 'origin', remoteUrlInput.trim());
      remoteUrlInput = '';
      linkRemoteOpen = false;
      notify('ok', 'Configured origin remote');
      await refreshAll();
    } catch (err) {
      notify('err', err instanceof Error ? err.message : String(err));
    } finally {
      opBusy = '';
    }
  };

  const handlePublishGitHub = async (e: Event): Promise<void> => {
    e.preventDefault();
    if (!activeProject || !publishRepoName.trim() || opBusy) return;
    opBusy = 'Publishing to GitHub...';
    try {
      const res = await CreateGitHubRepo(
        activeProject.id,
        workDir,
        publishRepoName.trim(),
        publishRepoDesc.trim(),
        publishPrivate,
      );
      publishGhOpen = false;
      notify('ok', res.summary || 'Published repository to GitHub');
      await refreshAll();
    } catch (err) {
      notify('err', err instanceof Error ? err.message : String(err));
    } finally {
      opBusy = '';
    }
  };

  // --- Changes Tab ---
  const loadChanges = async (): Promise<void> => {
    if (!activeProject) return;
    try {
      const [st, stList] = await Promise.all([
        GetStatus(activeProject.id, workDir),
        ListStashes(activeProject.id, workDir).catch(() => []),
      ]);
      wtStatus = st ?? null;
      stashes = stList ?? [];

      const files = st?.files ?? [];
      if (files.length === 0) {
        selectedFile = null;
        activeFileDiff = null;
        return;
      }
      // Keep selection if still present, otherwise pick the first file.
      const stillPresent =
        selectedFile &&
        files.some(
          (f) =>
            f.path === selectedFile!.path &&
            (selectedFile!.staged ? f.staged : f.unstaged || f.untracked),
        );
      if (stillPresent && selectedFile) {
        await loadFileDiff(selectedFile.path, selectedFile.staged);
      } else {
        const first = files[0];
        const staged = first.staged && !first.unstaged && !first.untracked;
        await selectChangedFile(first.path, staged);
      }
    } catch (err) {
      notify('err', err instanceof Error ? err.message : String(err));
    }
  };

  const selectChangedFile = async (path: string, staged: boolean): Promise<void> => {
    selectedFile = { path, staged };
    await loadFileDiff(path, staged);
  };

  const loadFileDiff = async (path: string, staged: boolean): Promise<void> => {
    if (!activeProject) return;
    loadingDiff = true;
    try {
      activeFileDiff = await GetFileDiff(activeProject.id, workDir, path, staged);
    } catch (err) {
      activeFileDiff = null;
      notify('err', err instanceof Error ? err.message : String(err));
    } finally {
      loadingDiff = false;
    }
  };

  const stagePaths = async (paths: string[]): Promise<void> => {
    if (!activeProject) return;
    try {
      await StageFiles(activeProject.id, workDir, paths);
      await refreshChangesOnly();
    } catch (err) {
      notify('err', err instanceof Error ? err.message : String(err));
    }
  };

  const unstagePaths = async (paths: string[]): Promise<void> => {
    if (!activeProject) return;
    try {
      await UnstageFiles(activeProject.id, workDir, paths);
      await refreshChangesOnly();
    } catch (err) {
      notify('err', err instanceof Error ? err.message : String(err));
    }
  };

  const handleDiscardFile = async (file: FileChange): Promise<void> => {
    if (!activeProject) return;
    if (!confirm(`Discard changes in ${file.path}? This cannot be undone.`)) return;
    try {
      await DiscardFile(activeProject.id, workDir, file.path, file.untracked);
      notify('ok', `Discarded ${file.path}`);
      await refreshChangesOnly();
    } catch (err) {
      notify('err', err instanceof Error ? err.message : String(err));
    }
  };

  const handleCommit = async (andPush: boolean): Promise<void> => {
    if (!activeProject || opBusy) return;
    const summary = commitSummary.trim();
    if (!summary && !commitAmend) {
      notify('err', 'Enter a commit summary message.');
      return;
    }
    const fullMsg = commitDesc.trim() ? `${summary}\n\n${commitDesc.trim()}` : summary;
    opBusy = andPush ? 'Committing & pushing...' : 'Committing...';
    try {
      // If nothing staged yet, auto-stage all changes for smooth flow.
      if (stagedFiles.length === 0 && unstagedFiles.length > 0) {
        await StageFiles(activeProject.id, workDir, []);
      }
      await Commit(activeProject.id, workDir, fullMsg, commitAmend);
      commitSummary = '';
      commitDesc = '';
      commitAmend = false;
      if (andPush && repoInfo?.remotes?.length) {
        const res = await Push(activeProject.id, workDir, repoInfo.defaultRemote || 'origin', repoInfo.branch || '', false, false);
        notify('ok', res.summary || 'Committed and pushed');
      } else {
        notify('ok', 'Committed changes');
      }
      await refreshChangesOnly();
    } catch (err) {
      notify('err', err instanceof Error ? err.message : String(err));
    } finally {
      opBusy = '';
    }
  };

  const handleStashSave = async (): Promise<void> => {
    if (!activeProject || opBusy) return;
    opBusy = 'Stashing...';
    try {
      await StashSave(activeProject.id, workDir, stashMessage.trim(), true);
      stashMessage = '';
      notify('ok', 'Saved changes to stash');
      await refreshChangesOnly();
    } catch (err) {
      notify('err', err instanceof Error ? err.message : String(err));
    } finally {
      opBusy = '';
    }
  };

  const handleStashPop = async (ref: string): Promise<void> => {
    if (!activeProject || opBusy) return;
    opBusy = 'Applying stash...';
    try {
      await StashPop(activeProject.id, workDir, ref);
      notify('ok', `Applied ${ref}`);
      await refreshChangesOnly();
    } catch (err) {
      notify('err', err instanceof Error ? err.message : String(err));
    } finally {
      opBusy = '';
    }
  };

  const handleStashDrop = async (ref: string): Promise<void> => {
    if (!activeProject) return;
    try {
      await StashDrop(activeProject.id, workDir, ref);
      notify('ok', `Dropped ${ref}`);
      await loadChanges();
    } catch (err) {
      notify('err', err instanceof Error ? err.message : String(err));
    }
  };

  // --- Code Browser Tab ---
  const loadCodeTree = async (dirPath: string): Promise<void> => {
    if (!activeProject) return;
    loadingCode = true;
    viewingFile = null;
    codePath = dirPath;
    try {
      treeEntries = (await ListRepoTree(activeProject.id, workDir, codeRef, dirPath)) ?? [];
    } catch (err) {
      treeEntries = [];
      notify('err', err instanceof Error ? err.message : String(err));
    } finally {
      loadingCode = false;
    }
  };

  const openCodeFile = async (entry: TreeEntry): Promise<void> => {
    if (!activeProject) return;
    if (entry.type === 'dir') {
      await loadCodeTree(entry.path);
      return;
    }
    loadingCode = true;
    try {
      viewingFile = await GetRepoFileContent(activeProject.id, workDir, codeRef, entry.path);
      codeViewMode = 'table';
    } catch (err) {
      notify('err', err instanceof Error ? err.message : String(err));
    } finally {
      loadingCode = false;
    }
  };

  const viewingTable = $derived.by<TabularDataset | null>(() => {
    if (!viewingFile) return null;
    if (viewingFile.table) {
      return normalizeBackendTableData(viewingFile.table);
    }
    if (viewingFile.binary) return null;
    const fmt = detectTabularFormatFromPath(viewingFile.path);
    if (fmt !== 'csv' && fmt !== 'tsv') return null;
    const sheet = parseDelimitedText(
      viewingFile.content ?? '',
      fmt === 'tsv' ? '\t' : ',',
      viewingFile.path.split('/').pop(),
    );
    if (sheet.headers.length === 0) return null;
    return {
      format: fmt,
      fileName: viewingFile.path.split('/').pop(),
      sheets: [sheet],
      raw: viewingFile.content ?? '',
      size: viewingFile.size,
    };
  });

  const highlightedCodeLines = $derived.by(() => {
    if (!viewingFile || viewingFile.binary) return [];
    return highlightCodeLines(viewingFile.content ?? '', viewingFile.path);
  });

  const copyViewingFile = async (): Promise<void> => {
    if (!viewingFile?.content) return;
    try {
      await navigator.clipboard.writeText(viewingFile.content);
      codeCopied = true;
      setTimeout(() => (codeCopied = false), 1500);
    } catch {}
  };

  // --- Commits & Compare Tab ---
  const loadCommits = async (append = false): Promise<void> => {
    if (!activeProject) return;
    loadingCommits = true;
    try {
      const skip = append ? commits.length : 0;
      const list = (await ListCommits(activeProject.id, workDir, commitsRef, 40, skip, '')) ?? [];
      commits = append ? [...commits, ...list] : list;
      if (!append && list.length > 0 && !selectedCommitSha) {
        await selectCommit(list[0].sha);
      }
    } catch (err) {
      notify('err', err instanceof Error ? err.message : String(err));
    } finally {
      loadingCommits = false;
    }
  };

  const selectCommit = async (sha: string): Promise<void> => {
    if (!activeProject) return;
    selectedCommitSha = sha;
    loadingCommitDetail = true;
    try {
      commitDetail = await GetCommitDetail(activeProject.id, workDir, sha);
    } catch (err) {
      commitDetail = null;
      notify('err', err instanceof Error ? err.message : String(err));
    } finally {
      loadingCommitDetail = false;
    }
  };

  const runCompare = async (): Promise<void> => {
    if (!activeProject || !compareBase || !compareHead) return;
    loadingCompare = true;
    try {
      compareResult = await CompareRefs(activeProject.id, workDir, compareBase, compareHead);
    } catch (err) {
      compareResult = null;
      notify('err', err instanceof Error ? err.message : String(err));
    } finally {
      loadingCompare = false;
    }
  };

  // --- Worktrees & Branches Tab ---
  const loadWorktreesAndBranches = async (): Promise<void> => {
    if (!activeProject) return;
    try {
      const [wts, brs] = await Promise.all([
        ListWorktrees(activeProject.id),
        ListBranches(activeProject.id, workDir),
      ]);
      worktrees = wts ?? [];
      branches = brs ?? [];
    } catch (err) {
      notify('err', err instanceof Error ? err.message : String(err));
    }
  };

  const handleCreateWorktree = async (e: Event): Promise<void> => {
    e.preventDefault();
    if (!activeProject || creatingWorktree) return;
    const cleanBranch = wtCreateNew ? sanitizeBranchInput(wtBranchName) : wtBranchName.trim();
    if (!cleanBranch) {
      notify('err', 'Enter a branch name for the worktree.');
      return;
    }
    creatingWorktree = true;
    try {
      const created = await CreateWorktree(activeProject.id, {
        branchName: cleanBranch,
        createNewBranch: wtCreateNew,
        baseRef: wtBaseRef.trim(),
        customPath: wtCustomPath.trim(),
      });
      wtBranchName = '';
      wtCustomPath = '';
      notify('ok', `Created worktree ${created.name} on ${created.branch}`);
      await refreshAll();
    } catch (err) {
      notify('err', err instanceof Error ? err.message : String(err));
    } finally {
      creatingWorktree = false;
    }
  };

  const handleRemoveWorktree = async (wt: WorktreeInfo, force = false): Promise<void> => {
    if (!activeProject || opBusy) return;
    if (!confirm(`${force ? 'Force remove' : 'Remove'} worktree "${wt.name}" (${wt.branch})?`)) return;
    opBusy = 'Removing worktree...';
    try {
      await RemoveWorktree(activeProject.id, wt.path, force);
      if (isSamePath(workDir, wt.path)) {
        workDir = '';
      }
      notify('ok', `Removed worktree ${wt.name}`);
      await refreshAll();
    } catch (err) {
      notify('err', err instanceof Error ? err.message : String(err));
    } finally {
      opBusy = '';
    }
  };

  const handleDeleteBranch = async (branch: BranchInfo, force = false): Promise<void> => {
    if (!activeProject || opBusy) return;
    if (!confirm(`${force ? 'Force delete' : 'Delete'} local branch "${branch.name}"?`)) return;
    opBusy = 'Deleting branch...';
    try {
      await DeleteBranch(activeProject.id, workDir, branch.name, force);
      notify('ok', `Deleted branch ${branch.name}`);
      await refreshAll();
    } catch (err) {
      notify('err', err instanceof Error ? err.message : String(err));
    } finally {
      opBusy = '';
    }
  };

  // --- Pull Requests Tab ---
  const loadPRs = async (): Promise<void> => {
    if (!activeProject) return;
    loadingPRs = true;
    try {
      const gh = await ensureGitHubStatus();
      if (!gh?.authenticated || !gh?.hasRemote) return;
      prs = (await ListPullRequests(activeProject.id, workDir, prStateFilter)) ?? [];
      if (selectedPRNumber && !prs.some((p) => p.number === selectedPRNumber)) {
        selectedPRNumber = null;
        prDetail = null;
      }
    } catch (err) {
      notify('err', err instanceof Error ? err.message : String(err));
    } finally {
      loadingPRs = false;
    }
  };

  const selectPR = async (num: number): Promise<void> => {
    if (!activeProject) return;
    selectedPRNumber = num;
    prDetailSubTab = 'conversation';
    loadingPRDetail = true;
    try {
      prDetail = await GetPullRequestDetail(activeProject.id, workDir, num);
    } catch (err) {
      prDetail = null;
      notify('err', err instanceof Error ? err.message : String(err));
    } finally {
      loadingPRDetail = false;
    }
  };

  const handleCreatePR = async (e: Event): Promise<void> => {
    e.preventDefault();
    if (!activeProject || !newPRTitle.trim() || opBusy) return;
    opBusy = 'Creating pull request...';
    try {
      const created = await CreatePullRequest(activeProject.id, workDir, {
        title: newPRTitle.trim(),
        body: newPRBody.trim(),
        baseBranch: newPRBase.trim() || ghStatus?.repo?.defaultBranch || 'main',
        headBranch: newPRHead.trim() || repoInfo?.branch || '',
        draft: newPRDraft,
        autoPush: newPRAutoPush,
      });
      newPROpen = false;
      newPRTitle = '';
      newPRBody = '';
      notify('ok', `Created PR #${created.number || ''} ${created.title}`);
      await loadPRs();
      if (created.number) await selectPR(created.number);
    } catch (err) {
      notify('err', err instanceof Error ? err.message : String(err));
    } finally {
      opBusy = '';
    }
  };

  const handleMergePR = async (num: number): Promise<void> => {
    if (!activeProject || opBusy) return;
    if (!confirm(`Merge PR #${num} using ${prMergeMethod}?`)) return;
    opBusy = `Merging PR #${num}...`;
    try {
      const res = await MergePullRequest(activeProject.id, workDir, num, prMergeMethod, prDeleteBranch);
      notify('ok', res.summary || `Merged PR #${num}`);
      await loadPRs();
      await selectPR(num);
    } catch (err) {
      notify('err', err instanceof Error ? err.message : String(err));
    } finally {
      opBusy = '';
    }
  };

  const handleTogglePRState = async (pr: PullRequestSummary): Promise<void> => {
    if (!activeProject || opBusy) return;
    opBusy = pr.state === 'OPEN' ? `Closing PR #${pr.number}...` : `Reopening PR #${pr.number}...`;
    try {
      if (pr.state === 'OPEN') {
        await ClosePullRequest(activeProject.id, workDir, pr.number);
        notify('ok', `Closed PR #${pr.number}`);
      } else {
        await ReopenPullRequest(activeProject.id, workDir, pr.number);
        notify('ok', `Reopened PR #${pr.number}`);
      }
      await loadPRs();
      await selectPR(pr.number);
    } catch (err) {
      notify('err', err instanceof Error ? err.message : String(err));
    } finally {
      opBusy = '';
    }
  };

  const handleCheckoutPR = async (num: number): Promise<void> => {
    if (!activeProject || opBusy) return;
    opBusy = `Checking out PR #${num}...`;
    try {
      const res = await CheckoutPullRequest(activeProject.id, workDir, num);
      notify('ok', res.summary || `Checked out PR #${num}`);
      await refreshAll();
    } catch (err) {
      notify('err', err instanceof Error ? err.message : String(err));
    } finally {
      opBusy = '';
    }
  };

  const handleCommentPR = async (e: Event): Promise<void> => {
    e.preventDefault();
    if (!activeProject || !selectedPRNumber || !prCommentDraft.trim() || opBusy) return;
    opBusy = 'Posting comment...';
    try {
      await CommentPullRequest(activeProject.id, workDir, selectedPRNumber, prCommentDraft.trim());
      prCommentDraft = '';
      notify('ok', 'Comment posted');
      await selectPR(selectedPRNumber);
    } catch (err) {
      notify('err', err instanceof Error ? err.message : String(err));
    } finally {
      opBusy = '';
    }
  };

  // --- Issues Tab ---
  const loadIssues = async (): Promise<void> => {
    if (!activeProject) return;
    loadingIssues = true;
    try {
      const gh = await ensureGitHubStatus();
      if (!gh?.authenticated || !gh?.hasRemote) return;
      issues = (await ListGitHubIssues(activeProject.id, workDir, issueStateFilter)) ?? [];
    } catch (err) {
      notify('err', err instanceof Error ? err.message : String(err));
    } finally {
      loadingIssues = false;
    }
  };

  const selectIssue = async (num: number): Promise<void> => {
    if (!activeProject) return;
    selectedIssueNumber = num;
    loadingIssueDetail = true;
    try {
      issueDetail = await GetGitHubIssueDetail(activeProject.id, workDir, num);
    } catch (err) {
      issueDetail = null;
      notify('err', err instanceof Error ? err.message : String(err));
    } finally {
      loadingIssueDetail = false;
    }
  };

  const handleCreateIssue = async (e: Event): Promise<void> => {
    e.preventDefault();
    if (!activeProject || !newIssueTitle.trim() || opBusy) return;
    opBusy = 'Creating issue...';
    try {
      const labels = newIssueLabels
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean);
      const created = await CreateGitHubIssue(activeProject.id, workDir, newIssueTitle.trim(), newIssueBody.trim(), labels);
      newIssueOpen = false;
      newIssueTitle = '';
      newIssueBody = '';
      newIssueLabels = '';
      notify('ok', `Created issue #${created.number || ''}`);
      await loadIssues();
      if (created.number) await selectIssue(created.number);
    } catch (err) {
      notify('err', err instanceof Error ? err.message : String(err));
    } finally {
      opBusy = '';
    }
  };

  const handleCommentIssue = async (e: Event): Promise<void> => {
    e.preventDefault();
    if (!activeProject || !selectedIssueNumber || !issueCommentDraft.trim() || opBusy) return;
    opBusy = 'Posting comment...';
    try {
      await CommentGitHubIssue(activeProject.id, workDir, selectedIssueNumber, issueCommentDraft.trim());
      issueCommentDraft = '';
      notify('ok', 'Comment posted');
      await selectIssue(selectedIssueNumber);
    } catch (err) {
      notify('err', err instanceof Error ? err.message : String(err));
    } finally {
      opBusy = '';
    }
  };

  const handleToggleIssueState = async (issue: GitHubIssueSummary): Promise<void> => {
    if (!activeProject || opBusy) return;
    const nextState = issue.state === 'OPEN' ? 'closed' : 'open';
    opBusy = 'Updating issue...';
    try {
      await SetGitHubIssueState(activeProject.id, workDir, issue.number, nextState);
      notify('ok', `Issue #${issue.number} ${nextState === 'open' ? 'reopened' : 'closed'}`);
      await loadIssues();
      await selectIssue(issue.number);
    } catch (err) {
      notify('err', err instanceof Error ? err.message : String(err));
    } finally {
      opBusy = '';
    }
  };

  const handleImportIssueAsTicket = async (detail: GitHubIssueDetail): Promise<void> => {
    if (!activeProject || opBusy) return;
    opBusy = 'Creating Steel ticket...';
    try {
      await CreateTicket({
        projectId: activeProject.id,
        parentId: null,
        title: `#${detail.issue.number} ${detail.issue.title}`,
        status: TicketStatus.StatusTodo,
        importance: TicketImportance.ImportanceImportant,
        urgency: TicketUrgency.UrgencyThisWeek,
        description: detail.body || '',
        documentation: `GitHub Issue: ${detail.issue.url}`,
        context: `Imported from GitHub issue #${detail.issue.number} (${detail.issue.url})`,
      });
      onTicketsChanged?.();
      notify('ok', `Imported issue #${detail.issue.number} as Steel ticket`);
    } catch (err) {
      notify('err', err instanceof Error ? err.message : String(err));
    } finally {
      opBusy = '';
    }
  };

  // --- Actions & Releases Tab ---
  const loadActionsAndReleases = async (): Promise<void> => {
    if (!activeProject) return;
    loadingActions = true;
    try {
      const gh = await ensureGitHubStatus();
      if (!gh?.authenticated || !gh?.hasRemote) return;
      const [runs, rels] = await Promise.all([
        ListWorkflowRuns(activeProject.id, workDir, actionsBranchFilter, 25).catch(() => []),
        ListReleases(activeProject.id, workDir, 15).catch(() => []),
      ]);
      workflowRuns = runs ?? [];
      releases = rels ?? [];
    } catch (err) {
      notify('err', err instanceof Error ? err.message : String(err));
    } finally {
      loadingActions = false;
    }
  };

  const handleRerunWorkflow = async (runId: number, failedOnly: boolean): Promise<void> => {
    if (!activeProject || opBusy) return;
    opBusy = 'Triggering rerun...';
    try {
      const res = await RerunWorkflowRun(activeProject.id, workDir, runId, failedOnly);
      notify('ok', res.summary || 'Re-triggered workflow');
      await loadActionsAndReleases();
    } catch (err) {
      notify('err', err instanceof Error ? err.message : String(err));
    } finally {
      opBusy = '';
    }
  };
</script>

<section class="git-page" aria-label="Git and GitHub workspace">
  <header class="git-header">
    <div class="header-left">
      <ProjectSelector
        {projects}
        {selectedProjectId}
        open={true}
        inline
        horizontal
        onSelect={onSelectProject}
      />

      {#if activeProject && repoInfo?.isGitRepo}
        <span class="head-sep" aria-hidden="true">/</span>
        <GitBranchSelector
          projectId={activeProject.id}
          {workDir}
          revision={gitRevision}
          onWorkDirChange={(nextWd) => {
            workDir = nextWd;
            void refreshAll();
          }}
        />
      {/if}

      {#if repoInfo?.hasGitHubRemote}
        <button
          type="button"
          class="gh-pill"
          title="Open repository on GitHub"
          onclick={() => void OpenExternalURL(repoInfo!.githubUrl)}
        >
          <svg viewBox="0 0 16 16" fill="currentColor" aria-hidden="true">
            <path d="M8 0C3.58 0 0 3.58 0 8c0 3.54 2.29 6.53 5.47 7.59.4.07.55-.17.55-.38 0-.19-.01-.82-.01-1.49-2.01.37-2.53-.49-2.69-.94-.09-.23-.48-.94-.82-1.13-.28-.15-.68-.52-.01-.53.63-.01 1.08.58 1.23.82.72 1.21 1.87.87 2.33.66.07-.52.28-.87.51-1.07-1.78-.2-3.64-.89-3.64-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82.64-.18 1.32-.27 2-.27.68 0 1.36.09 2 .27 1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.65 3.95.29.25.54.73.54 1.48 0 1.07-.01 1.93-.01 2.2 0 .21.15.46.55.38A8.013 8.013 0 0016 8c0-4.42-3.58-8-8-8z"/>
          </svg>
          <span>{repoInfo.githubOwner}/{repoInfo.githubRepo}</span>
          {#if ghStatus?.repo?.isPrivate}
            <span class="vis-tag">PRIVATE</span>
          {/if}
        </button>
      {/if}
    </div>

    {#if repoInfo?.isGitRepo}
      <div class="header-actions">
        {#if (repoInfo.remotes?.length ?? 0) > 0}
          <button type="button" class="act-btn" disabled={Boolean(opBusy)} onclick={() => void handleFetch()}>
            FETCH
          </button>
          <button type="button" class="act-btn" disabled={Boolean(opBusy)} onclick={() => void handlePull()}>
            PULL{#if repoInfo.behind > 0} ↓{repoInfo.behind}{/if}
          </button>
          <button
            type="button"
            class="act-btn primary"
            disabled={Boolean(opBusy)}
            onclick={() => void handlePush(false)}
          >
            PUSH{#if repoInfo.ahead > 0} ↑{repoInfo.ahead}{/if}
          </button>
        {/if}
        <button
          type="button"
          class="act-btn"
          disabled={loadingRepo || Boolean(opBusy)}
          onclick={() => void refreshAll()}
        >
          {opBusy || (loadingRepo ? 'SYNCING...' : 'REFRESH')}
        </button>
      </div>
    {/if}
  </header>

  {#if banner}
    <div class="toast-bar {banner.tone}">
      <span>{banner.text}</span>
      <button type="button" class="toast-close" onclick={() => (banner = null)}>×</button>
    </div>
  {/if}

  {#if !activeProject}
    <div class="center-empty">
      <h3>No project selected</h3>
      <p>Create or select a project to inspect git branches, worktrees, diffs, and GitHub pull requests.</p>
    </div>
  {:else if repoInfo && !repoInfo.isGitRepo}
    <div class="center-empty">
      <div class="empty-card">
        <span class="empty-kicker">LOCAL REPOSITORY</span>
        <h3>{activeProject.name} is not a Git repository yet</h3>
        <p>Initialize Git in <code>{activeProject.folder}</code> to track branches, create isolated worktrees, view diffs, and connect to GitHub.</p>
        <button type="button" class="act-btn primary lg" disabled={Boolean(opBusy)} onclick={() => void handleInitRepo()}>
          {opBusy || 'INITIALIZE GIT REPOSITORY'}
        </button>
      </div>
    </div>
  {:else if repoInfo?.isGitRepo}
    <!-- Optional Remote / GitHub Onboarding Strip when no remote is linked -->
    {#if (repoInfo.remotes?.length ?? 0) === 0}
      <div class="remote-strip">
        <div class="remote-strip-left">
          <span>No remote configured yet. Link a GitHub URL or publish this repo directly to GitHub.</span>
        </div>
        <div class="remote-strip-actions">
          <button
            type="button"
            class="act-btn"
            onclick={() => {
              linkRemoteOpen = !linkRemoteOpen;
              publishGhOpen = false;
            }}
          >
            LINK REMOTE
          </button>
          <button
            type="button"
            class="act-btn primary"
            onclick={() => {
              publishGhOpen = !publishGhOpen;
              linkRemoteOpen = false;
              publishRepoName = sanitizeBranchInput(activeProject.name);
            }}
          >
            PUBLISH TO GITHUB
          </button>
        </div>
      </div>

      {#if linkRemoteOpen}
        <form class="inline-panel" onsubmit={handleAddRemote}>
          <input
            type="text"
            class="metal-input"
            placeholder="https://github.com/owner/repo.git"
            bind:value={remoteUrlInput}
          />
          <button type="submit" class="act-btn primary" disabled={!remoteUrlInput.trim() || Boolean(opBusy)}>
            SAVE ORIGIN
          </button>
        </form>
      {/if}

      {#if publishGhOpen}
        <form class="inline-panel" onsubmit={handlePublishGitHub}>
          <input type="text" class="metal-input" placeholder="Repository name" bind:value={publishRepoName} />
          <input type="text" class="metal-input" placeholder="Description (optional)" bind:value={publishRepoDesc} />
          <label class="chk-lbl">
            <input type="checkbox" bind:checked={publishPrivate} />
            Private
          </label>
          <button type="submit" class="act-btn primary" disabled={!publishRepoName.trim() || Boolean(opBusy)}>
            CREATE & PUSH
          </button>
        </form>
      {/if}
    {/if}

    <!-- Tab Navigation -->
    <nav class="repo-tabs" aria-label="Repository sections">
      <button type="button" class="rtab" class:active={tab === 'changes'} onclick={() => switchTab('changes')}>
        CHANGES
      </button>
      <button type="button" class="rtab" class:active={tab === 'code'} onclick={() => switchTab('code')}>
        CODE
      </button>
      <button type="button" class="rtab" class:active={tab === 'commits'} onclick={() => switchTab('commits')}>
        COMMITS
      </button>
      <button type="button" class="rtab" class:active={tab === 'worktrees'} onclick={() => switchTab('worktrees')}>
        WORKTREES
      </button>
      <button type="button" class="rtab" class:active={tab === 'prs'} onclick={() => switchTab('prs')}>
        PULL REQUESTS
      </button>
      <button type="button" class="rtab" class:active={tab === 'issues'} onclick={() => switchTab('issues')}>
        ISSUES
      </button>
      <button type="button" class="rtab" class:active={tab === 'actions'} onclick={() => switchTab('actions')}>
        ACTIONS
      </button>
    </nav>

    <!-- Tab Panels -->
    <div class="git-body">
      {#if tab === 'changes'}
        <div class="split-layout">
          <aside class="side-rail">
            <div class="rail-section">
              <div class="rail-head">
                <span>STAGED</span>
                {#if stagedFiles.length > 0}
                  <button type="button" class="rail-btn" onclick={() => void unstagePaths([])}>UNSTAGE ALL</button>
                {/if}
              </div>
              {#if stagedFiles.length === 0}
                <div class="rail-empty">No staged files</div>
              {:else}
                {#each stagedFiles as f (f.path)}
                  {@const m = fileStatusMeta(f.status)}
                  <div class="file-row" class:selected={selectedFile?.path === f.path && selectedFile?.staged}>
                    <button type="button" class="file-pick" onclick={() => void selectChangedFile(f.path, true)}>
                      <span class="st-tag" style="color: {m.color}">{m.short}</span>
                      <span class="f-path" title={f.path}>{f.path}</span>
                    </button>
                    <button type="button" class="row-ico" title="Unstage" onclick={() => void unstagePaths([f.path])}>−</button>
                  </div>
                {/each}
              {/if}
            </div>

            <div class="rail-section">
              <div class="rail-head">
                <span>CHANGES</span>
                {#if unstagedFiles.length > 0}
                  <button type="button" class="rail-btn" onclick={() => void stagePaths([])}>STAGE ALL</button>
                {/if}
              </div>
              {#if unstagedFiles.length === 0}
                <div class="rail-empty">Working tree clean</div>
              {:else}
                {#each unstagedFiles as f (f.path)}
                  {@const m = fileStatusMeta(f.status)}
                  <div class="file-row" class:selected={selectedFile?.path === f.path && !selectedFile?.staged}>
                    <button type="button" class="file-pick" onclick={() => void selectChangedFile(f.path, false)}>
                      <span class="st-tag" style="color: {m.color}">{m.short}</span>
                      <span class="f-path" title={f.path}>{f.path}</span>
                    </button>
                    <button type="button" class="row-ico" title="Stage" onclick={() => void stagePaths([f.path])}>+</button>
                    <button type="button" class="row-ico danger" title="Discard" onclick={() => void handleDiscardFile(f)}>×</button>
                  </div>
                {/each}
              {/if}
            </div>

            <!-- Commit Box -->
            <div class="rail-section commit-box">
              <div class="rail-head"><span>COMMIT</span></div>
              <input
                type="text"
                class="metal-input"
                placeholder="Commit summary..."
                bind:value={commitSummary}
                onkeydown={(e) => {
                  if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') {
                    e.preventDefault();
                    void handleCommit(false);
                  }
                }}
              />
              <textarea
                class="metal-textarea"
                rows="3"
                placeholder="Extended description (optional)..."
                bind:value={commitDesc}
              ></textarea>
              <label class="chk-lbl">
                <input type="checkbox" bind:checked={commitAmend} />
                Amend last commit
              </label>
              <div class="commit-btns">
                <button
                  type="button"
                  class="act-btn primary"
                  disabled={Boolean(opBusy) || (!commitSummary.trim() && !commitAmend)}
                  onclick={() => void handleCommit(false)}
                >
                  COMMIT
                </button>
                {#if (repoInfo.remotes?.length ?? 0) > 0}
                  <button
                    type="button"
                    class="act-btn accent"
                    disabled={Boolean(opBusy) || (!commitSummary.trim() && !commitAmend)}
                    onclick={() => void handleCommit(true)}
                  >
                    COMMIT & PUSH
                  </button>
                {/if}
              </div>
            </div>

            <!-- Stashes -->
            <div class="rail-section">
              <div class="rail-head">
                <span>STASHES</span>
              </div>
              <div class="stash-create">
                <input
                  type="text"
                  class="metal-input sm"
                  placeholder="Stash message..."
                  bind:value={stashMessage}
                />
                <button
                  type="button"
                  class="rail-btn"
                  disabled={repoInfo.changedCount === 0 || Boolean(opBusy)}
                  onclick={() => void handleStashSave()}
                >
                  STASH
                </button>
              </div>
              {#each stashes as s (s.ref)}
                <div class="stash-row">
                  <div class="stash-info">
                    <span class="stash-ref">{s.ref}</span>
                    <span class="stash-msg">{s.message}</span>
                  </div>
                  <button type="button" class="rail-btn" onclick={() => void handleStashPop(s.ref)}>POP</button>
                  <button type="button" class="row-ico danger" title="Drop stash" onclick={() => void handleStashDrop(s.ref)}>×</button>
                </div>
              {/each}
            </div>
          </aside>

          <main class="main-pane">
            {#if loadingDiff}
              <div class="pane-msg">Loading diff...</div>
            {:else if activeFileDiff}
              <GitDiffViewer diffs={[activeFileDiff]} collapsible={false} />
            {:else}
              <div class="pane-msg">
                {wtStatus?.files?.length ? 'Select a changed file to view its diff.' : 'Working tree is clean — no uncommitted changes.'}
              </div>
            {/if}
          </main>
        </div>

      {:else if tab === 'code'}
        <div class="code-view">
          <div class="code-toolbar">
            <div class="breadcrumbs">
              <button type="button" class="crumb" onclick={() => void loadCodeTree('')}>
                {activeProject.name}
              </button>
              {#if codePath}
                {#each codePath.split('/') as seg, i}
                  {@const target = codePath.split('/').slice(0, i + 1).join('/')}
                  <span class="crumb-sep">/</span>
                  <button type="button" class="crumb" onclick={() => void loadCodeTree(target)}>
                    {seg}
                  </button>
                {/each}
              {/if}
              {#if viewingFile}
                <span class="crumb-sep">/</span>
                <span class="crumb current">{viewingFile.path.split('/').pop()}</span>
              {/if}
            </div>

            <div class="code-ref-wrap">
              <span class="ref-lbl">REF</span>
              <select
                class="metal-select"
                bind:value={codeRef}
                onchange={() => void loadCodeTree(codePath)}
              >
                <option value="WORKING_TREE">Working Tree ({repoInfo.branch})</option>
                {#each localBranches as b (b.name)}
                  <option value={b.name}>{b.name}</option>
                {/each}
              </select>
            </div>
          </div>

          {#if loadingCode}
            <div class="pane-msg">Loading repository files...</div>
          {:else if viewingFile}
            <div class="code-file-card">
              <div class="code-file-head">
                <div class="cf-left">
                  <button type="button" class="rail-btn" onclick={() => (viewingFile = null)}>← BACK</button>
                  <span class="cf-path">{viewingFile.path}</span>
                  {#if viewingTable?.format === 'xlsx'}
                    <span class="cf-meta">
                      {viewingTable.sheets.length} sheet{viewingTable.sheets.length === 1 ? '' : 's'} · {viewingFile.lineCount} rows · {formatBytes(viewingFile.size)}
                    </span>
                  {:else}
                    <span class="cf-meta">{viewingFile.lineCount} lines · {formatBytes(viewingFile.size)}</span>
                  {/if}
                </div>
                <div class="cf-actions">
                  {#if viewingTable && viewingTable.format !== 'xlsx'}
                    <div class="seg-toggle compact" role="tablist" aria-label="File view mode">
                      <button
                        type="button"
                        role="tab"
                        aria-selected={codeViewMode === 'table'}
                        class="seg-btn"
                        class:active={codeViewMode === 'table'}
                        onclick={() => (codeViewMode = 'table')}
                      >
                        TABLE
                      </button>
                      <button
                        type="button"
                        role="tab"
                        aria-selected={codeViewMode === 'raw'}
                        class="seg-btn"
                        class:active={codeViewMode === 'raw'}
                        onclick={() => (codeViewMode = 'raw')}
                      >
                        RAW
                      </button>
                    </div>
                  {/if}
                  {#if !viewingFile.binary && viewingTable?.format !== 'xlsx'}
                    <button type="button" class="rail-btn" onclick={() => void copyViewingFile()}>
                      {codeCopied ? 'COPIED ✓' : 'COPY RAW'}
                    </button>
                  {/if}
                </div>
              </div>

              {#if viewingFile.binary}
                <div class="pane-msg">Binary file ({formatBytes(viewingFile.size)}) - preview not available.</div>
              {:else if viewingTable && (viewingTable.format === 'xlsx' || codeViewMode === 'table')}
                <DataTableViewer
                  format={viewingTable.format}
                  label={viewingFile.path}
                  sheets={viewingTable.sheets}
                  raw={viewingTable.raw}
                  embedded={true}
                  maxHeight="min(68vh, 720px)"
                />
              {:else}
                <div class="code-lines-wrap">
                  <table class="code-table">
                    <tbody>
                      {#each highlightedCodeLines as htmlLine, idx}
                        <tr>
                          <td class="cl-num">{idx + 1}</td>
                          <td class="cl-src"><pre class="hljs-code">{@html htmlLine || ' '}</pre></td>
                        </tr>
                      {/each}
                    </tbody>
                  </table>
                </div>
              {/if}
            </div>
          {:else}
            <div class="tree-card">
              {#if codePath}
                {@const parentPath = codePath.split('/').slice(0, -1).join('/')}
                <button type="button" class="tree-row up" onclick={() => void loadCodeTree(parentPath)}>
                  <span class="t-name">..</span>
                  <span class="t-msg">Parent directory</span>
                  <span class="t-date"></span>
                </button>
              {/if}
              {#each treeEntries as entry (entry.path)}
                <button type="button" class="tree-row" onclick={() => void openCodeFile(entry)}>
                  <span class="t-name">
                    <span class="t-ico {entry.type}">{entry.type === 'dir' ? '▸' : '·'}</span>
                    {entry.name}
                  </span>
                  <span class="t-msg">{entry.lastCommitMessage || ''}</span>
                  <span class="t-date">{entry.lastCommitDate || (entry.type === 'file' ? formatBytes(entry.size) : '')}</span>
                </button>
              {:else}
                <div class="pane-msg">Empty directory.</div>
              {/each}
            </div>
          {/if}
        </div>

      {:else if tab === 'commits'}
        <div class="commits-top">
          <div class="seg-toggle">
            <button
              type="button"
              class="seg-btn"
              class:active={commitsMode === 'history'}
              onclick={() => {
                commitsMode = 'history';
                void loadCommits(false);
              }}
            >
              COMMIT LOG
            </button>
            <button
              type="button"
              class="seg-btn"
              class:active={commitsMode === 'compare'}
              onclick={() => {
                commitsMode = 'compare';
                void runCompare();
              }}
            >
              COMPARE BRANCHES
            </button>
          </div>

          {#if commitsMode === 'history'}
            <select class="metal-select" bind:value={commitsRef} onchange={() => void loadCommits(false)}>
              <option value="">Current HEAD ({repoInfo.branch})</option>
              {#each branches as b (b.name)}
                <option value={b.name}>{b.name}</option>
              {/each}
            </select>
          {:else}
            <div class="compare-controls">
              <span class="ref-lbl">BASE</span>
              <select class="metal-select" bind:value={compareBase} onchange={() => void runCompare()}>
                {#each branches as b (b.name)}
                  <option value={b.name}>{b.name}</option>
                {/each}
              </select>
              <span class="ref-lbl">← HEAD</span>
              <select class="metal-select" bind:value={compareHead} onchange={() => void runCompare()}>
                {#each branches as b (b.name)}
                  <option value={b.name}>{b.name}</option>
                {/each}
              </select>
              <button type="button" class="act-btn" onclick={() => void runCompare()}>COMPARE</button>
            </div>
          {/if}
        </div>

        {#if commitsMode === 'history'}
          <div class="split-layout">
            <aside class="side-rail wide">
              {#if loadingCommits && commits.length === 0}
                <div class="pane-msg">Loading commits...</div>
              {:else if commits.length === 0}
                <div class="pane-msg">No commits on this branch yet.</div>
              {:else}
                {#each commits as c (c.sha)}
                  <button
                    type="button"
                    class="commit-row"
                    class:selected={selectedCommitSha === c.sha}
                    onclick={() => void selectCommit(c.sha)}
                  >
                    <div class="cr-top">
                      <span class="cr-subj">{c.subject}</span>
                      <span class="sha-pill">{c.shortSha}</span>
                    </div>
                    <div class="cr-meta">
                      <span>{c.authorName}</span>
                      <span>·</span>
                      <span>{c.relativeDate}</span>
                    </div>
                    {#if (c.refs?.length ?? 0) > 0}
                      <div class="cr-refs">
                        {#each c.refs as r}
                          <span class="ref-pill">{r}</span>
                        {/each}
                      </div>
                    {/if}
                  </button>
                {/each}
                <button
                  type="button"
                  class="load-more-btn"
                  disabled={loadingCommits}
                  onclick={() => void loadCommits(true)}
                >
                  {loadingCommits ? 'LOADING...' : 'LOAD MORE COMMITS'}
                </button>
              {/if}
            </aside>

            <main class="main-pane">
              {#if loadingCommitDetail}
                <div class="pane-msg">Loading commit diff...</div>
              {:else if commitDetail}
                <div class="detail-head-card">
                  <div class="dh-top">
                    <h3>{commitDetail.commit.subject}</h3>
                    <span class="sha-pill lg">{commitDetail.commit.shortSha}</span>
                  </div>
                  {#if commitDetail.commit.body}
                    <pre class="commit-body">{commitDetail.commit.body}</pre>
                  {/if}
                  <div class="dh-stats">
                    <span>{commitDetail.commit.authorName}</span>
                    <span>·</span>
                    <span>{commitDetail.commit.relativeDate}</span>
                    <span>·</span>
                    <span>{commitDetail.filesChanged} file{commitDetail.filesChanged === 1 ? '' : 's'}</span>
                    <span class="stat-add">+{commitDetail.additions}</span>
                    <span class="stat-del">-{commitDetail.deletions}</span>
                  </div>
                </div>
                <GitDiffViewer diffs={commitDetail.diffs ?? []} />
              {:else}
                <div class="pane-msg">Select a commit to inspect its files and diff.</div>
              {/if}
            </main>
          </div>
        {:else}
          <div class="compare-body">
            {#if loadingCompare}
              <div class="pane-msg">Comparing {compareBase}...{compareHead}...</div>
            {:else if compareResult}
              <div class="detail-head-card">
                <div class="dh-top">
                  <h3>Comparing <code>{compareResult.baseRef}</code> ... <code>{compareResult.headRef}</code></h3>
                  {#if repoInfo?.hasGitHubRemote}
                    <button
                      type="button"
                      class="act-btn primary"
                      onclick={() => {
                        newPRBase = compareResult!.baseRef;
                        newPRHead = compareResult!.headRef;
                        newPROpen = true;
                        switchTab('prs');
                      }}
                    >
                      CREATE PULL REQUEST
                    </button>
                  {/if}
                </div>
                <div class="dh-stats">
                  <span>{compareResult.ahead} commit{compareResult.ahead === 1 ? '' : 's'} ahead</span>
                  <span>·</span>
                  <span>{compareResult.behind} behind</span>
                  <span>·</span>
                  <span>{compareResult.filesChanged} files changed</span>
                  <span class="stat-add">+{compareResult.additions}</span>
                  <span class="stat-del">-{compareResult.deletions}</span>
                </div>
              </div>
              <GitDiffViewer diffs={compareResult.diffs ?? []} emptyMessage="No file differences between these refs." />
            {:else}
              <div class="pane-msg">Choose two refs to compare.</div>
            {/if}
          </div>
        {/if}

      {:else if tab === 'worktrees'}
        <div class="wt-page">
          <form class="wt-create-card" onsubmit={handleCreateWorktree}>
            <div class="card-head">
              <span>CREATE ISOLATED WORKTREE</span>
              <span class="card-sub">Separate working directory & independent agent locks</span>
            </div>
            <div class="wt-form-grid">
              <div class="wt-toggle-col">
                <button
                  type="button"
                  class="seg-btn"
                  class:active={wtCreateNew}
                  onclick={() => (wtCreateNew = true)}
                >
                  New Branch
                </button>
                <button
                  type="button"
                  class="seg-btn"
                  class:active={!wtCreateNew}
                  onclick={() => (wtCreateNew = false)}
                >
                  Existing Branch
                </button>
              </div>

              {#if wtCreateNew}
                <input
                  type="text"
                  class="metal-input"
                  placeholder="Branch name (e.g. feat/auth-flow)"
                  bind:value={wtBranchName}
                  disabled={creatingWorktree}
                />
                <select class="metal-select" bind:value={wtBaseRef} disabled={creatingWorktree}>
                  <option value="">Base: current HEAD ({repoInfo.branch})</option>
                  {#each localBranches as b (b.name)}
                    <option value={b.name}>Base: {b.name}</option>
                  {/each}
                </select>
              {:else}
                <select class="metal-select" bind:value={wtBranchName} disabled={creatingWorktree}>
                  <option value="">Pick existing branch...</option>
                  {#each branches.filter((b) => !b.worktreePath) as b (b.name)}
                    <option value={b.name}>{b.name}</option>
                  {/each}
                </select>
              {/if}

              <input
                type="text"
                class="metal-input"
                placeholder="Custom path (optional — defaults to ~/.steel/worktrees)"
                bind:value={wtCustomPath}
                disabled={creatingWorktree}
              />

              <button
                type="submit"
                class="act-btn primary"
                disabled={creatingWorktree || !wtBranchName.trim()}
              >
                {creatingWorktree ? 'CREATING...' : '+ CREATE WORKTREE'}
              </button>
            </div>
          </form>

          <div class="wt-grid">
            {#each worktrees as wt (wt.path)}
              {@const isCurrent = isSamePath(wt.path, workDir || repoInfo.workDir)}
              <article class="wt-card" class:active={isCurrent}>
                <div class="wt-card-top">
                  <div class="wt-badges">
                    <span class="tag {wt.isMain ? 'muted' : 'wt'}">{wt.isMain ? 'MAIN' : 'WORKTREE'}</span>
                    <span class="wt-branch">{wt.branch || wt.headSha}</span>
                    {#if wt.dirty}
                      <span class="tag warn">{wt.changedCount} uncommitted</span>
                    {:else}
                      <span class="tag ok">CLEAN</span>
                    {/if}
                  </div>
                  <span class="sha-pill">{wt.headSha}</span>
                </div>
                <div class="wt-path" title={wt.path}>{wt.path}</div>
                <div class="wt-card-actions">
                  {#if onStartChatInWorktree}
                    <button
                      type="button"
                      class="act-btn primary"
                      onclick={() => onStartChatInWorktree?.(activeProject, wt.isMain ? '' : wt.path)}
                    >
                      START CHAT HERE
                    </button>
                  {/if}
                  <button
                    type="button"
                    class="act-btn"
                    onclick={() => {
                      workDir = wt.isMain ? '' : wt.path;
                      void refreshAll();
                    }}
                  >
                    {isCurrent ? 'ACTIVE' : 'INSPECT'}
                  </button>
                  <button
                    type="button"
                    class="act-btn"
                    onclick={() => void OpenWorktreeFolder(activeProject.id, wt.isMain ? '' : wt.path)}
                  >
                    FOLDER
                  </button>
                  {#if !wt.isMain}
                    <button
                      type="button"
                      class="act-btn danger"
                      onclick={() => void handleRemoveWorktree(wt, wt.dirty)}
                    >
                      REMOVE
                    </button>
                  {/if}
                </div>
              </article>
            {/each}
          </div>

          <div class="branches-table-card">
            <div class="card-head">
              <span>LOCAL BRANCHES</span>
              <span class="card-sub">Remotes: {remoteBranches.length}</span>
            </div>
            <div class="br-rows">
              {#each localBranches as b (b.name)}
                <div class="br-row">
                  <div class="br-left">
                    <span class="br-name" class:current={b.isCurrent}>{b.name}</span>
                    {#if b.isCurrent}<span class="tag ok">CURRENT</span>{/if}
                    {#if b.upstream}<span class="tag muted">→ {b.upstream}</span>{/if}
                    {#if b.ahead > 0}<span class="tag ok">↑{b.ahead}</span>{/if}
                    {#if b.behind > 0}<span class="tag warn">↓{b.behind}</span>{/if}
                    <span class="br-subj">{b.commitSubject}</span>
                  </div>
                  <div class="br-right">
                    <span class="br-date">{b.commitDate}</span>
                    {#if (repoInfo.remotes?.length ?? 0) > 0}
                      <button
                        type="button"
                        class="rail-btn"
                        onclick={() => void Push(activeProject.id, workDir, repoInfo!.defaultRemote || 'origin', b.name, true, false).then((r) => { notify('ok', r.summary); void refreshAll(); }).catch((e) => notify('err', String(e)))}
                      >
                        PUSH
                      </button>
                    {/if}
                    {#if !b.isCurrent && !b.worktreePath}
                      <button type="button" class="rail-btn danger" onclick={() => void handleDeleteBranch(b, false)}>
                        DELETE
                      </button>
                    {/if}
                  </div>
                </div>
              {/each}
            </div>
          </div>
        </div>

      {:else if tab === 'prs'}
        {#if !ghStatus}
          <div class="pane-msg">Checking GitHub status...</div>
        {:else if !ghStatus.ghInstalled || !ghStatus.authenticated || !ghStatus.hasRemote}
          <div class="gh-gate">
            <h3>GitHub Pull Requests</h3>
            {#if !ghStatus?.ghInstalled}
              <p>Install the GitHub CLI (<code>gh</code>) on your system PATH to view, create, review, and merge pull requests directly inside Steel.</p>
            {:else if !ghStatus?.authenticated}
              <p>Sign in with <code>gh auth login</code> in your terminal, then click Refresh.</p>
            {:else}
              <p>Link this project to a GitHub remote (or click <strong>Publish to GitHub</strong> above) to manage Pull Requests.</p>
            {/if}
          </div>
        {:else}
          <div class="gh-toolbar">
            <div class="seg-toggle">
              {#each (['open', 'merged', 'closed', 'all'] as const) as st}
                <button
                  type="button"
                  class="seg-btn"
                  class:active={prStateFilter === st}
                  onclick={() => {
                    prStateFilter = st;
                    void loadPRs();
                  }}
                >
                  {st.toUpperCase()}
                </button>
              {/each}
            </div>
            <button
              type="button"
              class="act-btn primary"
              onclick={() => {
                newPROpen = !newPROpen;
                if (newPROpen) {
                  newPRBase = ghStatus?.repo?.defaultBranch || 'main';
                  newPRHead = repoInfo?.branch || '';
                }
              }}
            >
              {newPROpen ? 'CLOSE FORM' : '+ NEW PULL REQUEST'}
            </button>
          </div>

          {#if newPROpen}
            <form class="create-card" onsubmit={handleCreatePR}>
              <div class="card-head"><span>OPEN PULL REQUEST</span></div>
              <div class="form-row">
                <input type="text" class="metal-input" placeholder="Pull request title" bind:value={newPRTitle} />
              </div>
              <div class="form-row two">
                <input type="text" class="metal-input" placeholder="Base branch (e.g. main)" bind:value={newPRBase} />
                <input type="text" class="metal-input" placeholder="Head branch" bind:value={newPRHead} />
              </div>
              <textarea class="metal-textarea" rows="4" placeholder="Describe your changes (Markdown supported)..." bind:value={newPRBody}></textarea>
              <div class="form-foot">
                <label class="chk-lbl"><input type="checkbox" bind:checked={newPRDraft} /> Draft PR</label>
                <label class="chk-lbl"><input type="checkbox" bind:checked={newPRAutoPush} /> Push branch first</label>
                <button type="submit" class="act-btn primary" disabled={!newPRTitle.trim() || Boolean(opBusy)}>
                  CREATE PULL REQUEST
                </button>
              </div>
            </form>
          {/if}

          <div class="split-layout">
            <aside class="side-rail wide">
              {#if loadingPRs}
                <div class="pane-msg">Loading pull requests...</div>
              {:else if prs.length === 0}
                <div class="pane-msg">No {prStateFilter} pull requests.</div>
              {:else}
                {#each prs as pr (pr.number)}
                  {@const st = prStateMeta(pr)}
                  {@const ck = checksStateMeta(pr.checksState)}
                  <button
                    type="button"
                    class="commit-row"
                    class:selected={selectedPRNumber === pr.number}
                    onclick={() => void selectPR(pr.number)}
                  >
                    <div class="cr-top">
                      <span class="st-pill" style="color: {st.color}">{st.short}</span>
                      <span class="cr-subj">#{pr.number} {pr.title}</span>
                    </div>
                    <div class="cr-meta">
                      <span>{pr.author}</span>
                      <span>·</span>
                      <code>{pr.headRefName} → {pr.baseRefName}</code>
                      {#if pr.checksState !== 'NONE'}
                        <span class="mini-ck" style="color: {ck.color}">{ck.short}</span>
                      {/if}
                    </div>
                    <div class="cr-meta">
                      <span class="stat-add">+{pr.additions}</span>
                      <span class="stat-del">-{pr.deletions}</span>
                      <span>· {pr.changedFiles} files · {formatCompactTime(pr.updatedAt)}</span>
                    </div>
                  </button>
                {/each}
              {/if}
            </aside>

            <main class="main-pane">
              {#if loadingPRDetail}
                <div class="pane-msg">Loading PR details & diff...</div>
              {:else if prDetail}
                {@const pr = prDetail.pr}
                {@const st = prStateMeta(pr)}
                <div class="detail-head-card">
                  <div class="dh-top">
                    <div class="dh-title-wrap">
                      <span class="st-pill" style="color: {st.color}">{st.short}</span>
                      <h3>#{pr.number} {pr.title}</h3>
                    </div>
                    <div class="dh-actions">
                      <button type="button" class="act-btn" onclick={() => void handleCheckoutPR(pr.number)}>
                        CHECKOUT
                      </button>
                      {#if pr.state === 'OPEN' || pr.state === 'CLOSED'}
                        <button type="button" class="act-btn" onclick={() => void handleTogglePRState(pr)}>
                          {pr.state === 'OPEN' ? 'CLOSE' : 'REOPEN'}
                        </button>
                      {/if}
                      <button type="button" class="act-btn" onclick={() => void OpenExternalURL(pr.url)}>
                        GITHUB ↗
                      </button>
                    </div>
                  </div>
                  <div class="dh-stats">
                    <span>{pr.author}</span>
                    <span>wants to merge</span>
                    <code>{pr.headRefName}</code>
                    <span>into</span>
                    <code>{pr.baseRefName}</code>
                    <span class="stat-add">+{pr.additions}</span>
                    <span class="stat-del">-{pr.deletions}</span>
                  </div>

                  {#if pr.state === 'OPEN'}
                    <div class="merge-bar">
                      <select class="metal-select sm" bind:value={prMergeMethod}>
                        <option value="squash">Squash and merge</option>
                        <option value="merge">Create merge commit</option>
                        <option value="rebase">Rebase and merge</option>
                      </select>
                      <label class="chk-lbl"><input type="checkbox" bind:checked={prDeleteBranch} /> Delete branch</label>
                      <button type="button" class="act-btn primary" disabled={Boolean(opBusy)} onclick={() => void handleMergePR(pr.number)}>
                        MERGE PR
                      </button>
                    </div>
                  {/if}

                  <div class="subtabs">
                    <button type="button" class="stab" class:active={prDetailSubTab === 'conversation'} onclick={() => (prDetailSubTab = 'conversation')}>
                      CONVERSATION ({prDetail.comments?.length ?? 0})
                    </button>
                    <button type="button" class="stab" class:active={prDetailSubTab === 'files'} onclick={() => (prDetailSubTab = 'files')}>
                      FILES CHANGED ({prDetail.diffs?.length ?? 0})
                    </button>
                  </div>
                </div>

                {#if prDetailSubTab === 'conversation'}
                  {#if (prDetail.checks?.length ?? 0) > 0}
                    <div class="checks-card">
                      <div class="card-head"><span>STATUS CHECKS</span></div>
                      <div class="checks-list">
                        {#each prDetail.checks as c}
                          {@const m = workflowRunMeta({ status: c.status, conclusion: c.conclusion })}
                          <div class="check-row">
                            <span class="st-pill" style="color: {m.color}">{m.short}</span>
                            <span class="check-name">{c.name}</span>
                            {#if c.url}
                              <button type="button" class="rail-btn" onclick={() => void OpenExternalURL(c.url)}>LOGS ↗</button>
                            {/if}
                          </div>
                        {/each}
                      </div>
                    </div>
                  {/if}

                  <div class="md-card">
                    <div class="md-author">{pr.author} · {formatCompactTime(pr.createdAt)}</div>
                    <div class="md-body">{@html renderMarkdown(prDetail.body || '_No description provided._')}</div>
                  </div>

                  {#each prDetail.comments as c}
                    <div class="md-card">
                      <div class="md-author">{c.author} · {formatCompactTime(c.createdAt)}</div>
                      <div class="md-body">{@html renderMarkdown(c.body)}</div>
                    </div>
                  {/each}

                  <form class="comment-form" onsubmit={handleCommentPR}>
                    <textarea class="metal-textarea" rows="3" placeholder="Leave a comment on this pull request..." bind:value={prCommentDraft}></textarea>
                    <div class="form-foot">
                      <button type="submit" class="act-btn primary" disabled={!prCommentDraft.trim() || Boolean(opBusy)}>
                        COMMENT
                      </button>
                    </div>
                  </form>
                {:else}
                  <GitDiffViewer diffs={prDetail.diffs ?? []} emptyMessage="No file diff available for this PR." />
                {/if}
              {:else}
                <div class="pane-msg">Select a pull request to view checks, discussion, and file diffs.</div>
              {/if}
            </main>
          </div>
        {/if}

      {:else if tab === 'issues'}
        {#if !ghStatus}
          <div class="pane-msg">Checking GitHub status...</div>
        {:else if !ghStatus.ghInstalled || !ghStatus.authenticated || !ghStatus.hasRemote}
          <div class="gh-gate">
            <h3>GitHub Issues</h3>
            <p>Connect a GitHub remote and authenticate with <code>gh auth login</code> to browse, create, comment on, and import GitHub issues into Steel tickets.</p>
          </div>
        {:else}
          <div class="gh-toolbar">
            <div class="seg-toggle">
              {#each (['open', 'closed', 'all'] as const) as st}
                <button
                  type="button"
                  class="seg-btn"
                  class:active={issueStateFilter === st}
                  onclick={() => {
                    issueStateFilter = st;
                    void loadIssues();
                  }}
                >
                  {st.toUpperCase()}
                </button>
              {/each}
            </div>
            <button type="button" class="act-btn primary" onclick={() => (newIssueOpen = !newIssueOpen)}>
              {newIssueOpen ? 'CLOSE FORM' : '+ NEW ISSUE'}
            </button>
          </div>

          {#if newIssueOpen}
            <form class="create-card" onsubmit={handleCreateIssue}>
              <div class="card-head"><span>OPEN GITHUB ISSUE</span></div>
              <input type="text" class="metal-input" placeholder="Issue title" bind:value={newIssueTitle} />
              <input type="text" class="metal-input" placeholder="Labels (comma-separated, optional)" bind:value={newIssueLabels} />
              <textarea class="metal-textarea" rows="4" placeholder="Issue details (Markdown)..." bind:value={newIssueBody}></textarea>
              <div class="form-foot">
                <button type="submit" class="act-btn primary" disabled={!newIssueTitle.trim() || Boolean(opBusy)}>
                  CREATE ISSUE
                </button>
              </div>
            </form>
          {/if}

          <div class="split-layout">
            <aside class="side-rail wide">
              {#if loadingIssues}
                <div class="pane-msg">Loading issues...</div>
              {:else if issues.length === 0}
                <div class="pane-msg">No {issueStateFilter} issues found.</div>
              {:else}
                {#each issues as iss (iss.number)}
                  <button
                    type="button"
                    class="commit-row"
                    class:selected={selectedIssueNumber === iss.number}
                    onclick={() => void selectIssue(iss.number)}
                  >
                    <div class="cr-top">
                      <span class="st-pill {iss.state === 'OPEN' ? 'iss-open' : 'iss-closed'}">{iss.state}</span>
                      <span class="cr-subj">#{iss.number} {iss.title}</span>
                    </div>
                    <div class="cr-meta">
                      <span>{iss.author}</span>
                      <span>·</span>
                      <span>{iss.commentCount} comments</span>
                      <span>·</span>
                      <span>{formatCompactTime(iss.updatedAt)}</span>
                    </div>
                    {#if (iss.labels?.length ?? 0) > 0}
                      <div class="cr-refs">
                        {#each iss.labels as lbl}
                          <span class="ref-pill">{lbl}</span>
                        {/each}
                      </div>
                    {/if}
                  </button>
                {/each}
              {/if}
            </aside>

            <main class="main-pane">
              {#if loadingIssueDetail}
                <div class="pane-msg">Loading issue...</div>
              {:else if issueDetail}
                {@const iss = issueDetail.issue}
                <div class="detail-head-card">
                  <div class="dh-top">
                    <div class="dh-title-wrap">
                      <span class="st-pill {iss.state === 'OPEN' ? 'iss-open' : 'iss-closed'}">{iss.state}</span>
                      <h3>#{iss.number} {iss.title}</h3>
                    </div>
                    <div class="dh-actions">
                      <button type="button" class="act-btn accent" onclick={() => void handleImportIssueAsTicket(issueDetail!)}>
                        + IMPORT AS TICKET
                      </button>
                      <button type="button" class="act-btn" onclick={() => void handleToggleIssueState(iss)}>
                        {iss.state === 'OPEN' ? 'CLOSE' : 'REOPEN'}
                      </button>
                      <button type="button" class="act-btn" onclick={() => void OpenExternalURL(iss.url)}>
                        GITHUB ↗
                      </button>
                    </div>
                  </div>
                  <div class="dh-stats">
                    <span>Opened by {iss.author}</span>
                    <span>·</span>
                    <span>{formatCompactTime(iss.createdAt)}</span>
                  </div>
                </div>

                <div class="md-card">
                  <div class="md-body">{@html renderMarkdown(issueDetail.body || '_No description provided._')}</div>
                </div>

                {#each issueDetail.comments as c}
                  <div class="md-card">
                    <div class="md-author">{c.author} · {formatCompactTime(c.createdAt)}</div>
                    <div class="md-body">{@html renderMarkdown(c.body)}</div>
                  </div>
                {/each}

                <form class="comment-form" onsubmit={handleCommentIssue}>
                  <textarea class="metal-textarea" rows="3" placeholder="Add a comment..." bind:value={issueCommentDraft}></textarea>
                  <div class="form-foot">
                    <button type="submit" class="act-btn primary" disabled={!issueCommentDraft.trim() || Boolean(opBusy)}>
                      COMMENT
                    </button>
                  </div>
                </form>
              {:else}
                <div class="pane-msg">Select an issue to inspect it or import it as a Steel ticket.</div>
              {/if}
            </main>
          </div>
        {/if}

      {:else if tab === 'actions'}
        {#if !ghStatus}
          <div class="pane-msg">Checking GitHub status...</div>
        {:else if !ghStatus.ghInstalled || !ghStatus.authenticated || !ghStatus.hasRemote}
          <div class="gh-gate">
            <h3>GitHub Actions & Releases</h3>
            <p>Connect a GitHub remote and authenticate with <code>gh auth login</code> to monitor CI workflow runs, re-run failed jobs, and inspect releases.</p>
          </div>
        {:else}
          <div class="actions-page">
            <div class="gh-toolbar">
              <div class="compare-controls">
                <span class="ref-lbl">BRANCH</span>
                <select
                  class="metal-select"
                  bind:value={actionsBranchFilter}
                  onchange={() => void loadActionsAndReleases()}
                >
                  <option value="">All branches</option>
                  {#each localBranches as b (b.name)}
                    <option value={b.name}>{b.name}</option>
                  {/each}
                </select>
              </div>
              <button type="button" class="act-btn" disabled={loadingActions} onclick={() => void loadActionsAndReleases()}>
                {loadingActions ? 'LOADING...' : 'REFRESH RUNS'}
              </button>
            </div>

            <div class="branches-table-card">
              <div class="card-head"><span>WORKFLOW RUNS</span></div>
              {#if workflowRuns.length === 0}
                <div class="pane-msg">No GitHub Actions runs found.</div>
              {:else}
                <div class="br-rows">
                  {#each workflowRuns as r (r.id)}
                    {@const m = workflowRunMeta(r)}
                    <div class="br-row">
                      <div class="br-left">
                        <span class="st-pill" style="color: {m.color}">{m.short}</span>
                        <span class="br-name">{r.displayTitle || r.name}</span>
                        <span class="tag muted">{r.workflowName}</span>
                        <span class="tag wt">{r.headBranch}</span>
                        <span class="sha-pill">{r.headSha}</span>
                      </div>
                      <div class="br-right">
                        <span class="br-date">{formatCompactTime(r.updatedAt)}</span>
                        {#if r.conclusion === 'failure'}
                          <button type="button" class="rail-btn" onclick={() => void handleRerunWorkflow(r.id, true)}>
                            RERUN FAILED
                          </button>
                        {/if}
                        <button type="button" class="rail-btn" onclick={() => void handleRerunWorkflow(r.id, false)}>
                          RERUN
                        </button>
                        <button type="button" class="rail-btn" onclick={() => void OpenExternalURL(r.url)}>
                          OPEN ↗
                        </button>
                      </div>
                    </div>
                  {/each}
                </div>
              {/if}
            </div>

            <div class="branches-table-card">
              <div class="card-head"><span>RELEASES</span></div>
              {#if releases.length === 0}
                <div class="pane-msg">No GitHub releases published yet.</div>
              {:else}
                <div class="br-rows">
                  {#each releases as rel (rel.tagName)}
                    <div class="br-row">
                      <div class="br-left">
                        <span class="sha-pill">{rel.tagName}</span>
                        <span class="br-name">{rel.name || rel.tagName}</span>
                        {#if rel.isLatest}<span class="tag ok">LATEST</span>{/if}
                        {#if rel.isPrerelease}<span class="tag warn">PRE-RELEASE</span>{/if}
                        {#if rel.isDraft}<span class="tag muted">DRAFT</span>{/if}
                      </div>
                      <div class="br-right">
                        <span class="br-date">{formatCompactTime(rel.publishedAt)}</span>
                        <button type="button" class="rail-btn" onclick={() => void OpenExternalURL(rel.url)}>
                          OPEN ↗
                        </button>
                      </div>
                    </div>
                  {/each}
                </div>
              {/if}
            </div>
          </div>
        {/if}
      {/if}
    </div>
  {/if}
</section>

<style>
  .git-page {
    flex: 1 1 auto;
    min-height: 0;
    display: flex;
    flex-direction: column;
    background: var(--bg);
    color: #e4e4e7;
    overflow: hidden;
  }

  .git-header {
    flex: 0 0 auto;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 12px 20px 6px;
    flex-wrap: wrap;
  }

  .header-left {
    display: flex;
    align-items: center;
    gap: 10px;
    min-width: 0;
    flex-wrap: wrap;
  }

  .head-sep {
    color: #3a3a42;
    font-size: 12px;
    user-select: none;
  }

  .gh-pill {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 3px 4px;
    border-radius: 5px;
    border: none;
    background: transparent;
    color: #52525b;
    font-size: 11px;
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    cursor: pointer;
    text-shadow:
      0 -1px 0 rgba(0, 0, 0, 0.95),
      0 0.75px 0 rgba(255, 255, 255, 0.12);
    transition: color 140ms ease, text-shadow 140ms ease;
  }

  .gh-pill svg {
    width: 12px;
    height: 12px;
    color: currentColor;
  }

  .gh-pill:hover {
    color: #e4e4e7;
    text-shadow:
      0 0 3px rgba(228, 228, 231, 0.32),
      0 0 7px rgba(161, 161, 170, 0.16);
  }

  .vis-tag {
    font-size: 8.5px;
    font-weight: 700;
    letter-spacing: 0.1em;
    color: #d4a359;
    text-shadow: none;
  }

  .header-actions {
    display: flex;
    align-items: center;
    gap: 12px;
  }

  .act-btn {
    padding: 4px 2px;
    border-radius: 4px;
    border: none;
    background: transparent;
    color: #52525b;
    font-size: 9.5px;
    font-weight: 700;
    letter-spacing: 0.13em;
    cursor: pointer;
    text-shadow:
      0 -1px 0 rgba(0, 0, 0, 0.95),
      0 0.75px 0 rgba(255, 255, 255, 0.12);
    transition: color 140ms ease, text-shadow 140ms ease;
  }

  .act-btn:hover:not(:disabled) {
    color: #e4e4e7;
    text-shadow:
      0 0 3px rgba(228, 228, 231, 0.36),
      0 0 7px rgba(161, 161, 170, 0.18);
  }

  .act-btn.primary {
    color: #a1a1aa;
  }

  .act-btn.primary:hover:not(:disabled) {
    color: #f4f4f5;
    text-shadow:
      0 0 3px rgba(244, 244, 245, 0.42),
      0 0 8px rgba(161, 161, 170, 0.22);
  }

  .act-btn.accent {
    color: #71717a;
  }

  .act-btn.accent:hover:not(:disabled) {
    color: #e4e4e7;
    text-shadow:
      0 0 3px rgba(228, 228, 231, 0.36),
      0 0 7px rgba(161, 161, 170, 0.18);
  }

  .act-btn.danger {
    color: #71717a;
  }

  .act-btn.danger:hover:not(:disabled) {
    color: #f87171;
    text-shadow: 0 0 6px rgba(248, 113, 113, 0.32);
  }

  .act-btn.lg {
    padding: 6px 4px;
    font-size: 10px;
  }

  .act-btn:disabled {
    opacity: 0.32;
    cursor: default;
  }

  .toast-bar {
    flex: 0 0 auto;
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 6px 20px;
    font-size: 11.5px;
  }

  .toast-bar.ok {
    background: rgba(74, 222, 128, 0.08);
    color: #86efac;
  }

  .toast-bar.err {
    background: rgba(248, 113, 113, 0.1);
    color: #fca5a5;
  }

  .toast-close {
    border: none;
    background: transparent;
    color: inherit;
    font-size: 14px;
    opacity: 0.7;
    cursor: pointer;
  }

  .toast-close:hover {
    opacity: 1;
  }

  .remote-strip {
    flex: 0 0 auto;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    margin: 4px 20px 2px;
    padding: 8px 14px;
    border-radius: 9px;
    background: #141417;
    border: 1px solid #09090b;
    font-size: 11.5px;
    color: #71717a;
    box-shadow: inset 0 1px 2px rgba(0, 0, 0, 0.35), 0 1px 0 rgba(255, 255, 255, 0.04);
  }

  .remote-strip-left {
    display: flex;
    align-items: center;
    gap: 8px;
  }

  .remote-strip-actions {
    display: flex;
    align-items: center;
    gap: 14px;
    flex-shrink: 0;
  }

  .inline-panel {
    flex: 0 0 auto;
    display: flex;
    align-items: center;
    gap: 10px;
    margin: 4px 20px 2px;
    padding: 8px 12px;
    border-radius: 9px;
    background: #141417;
    border: 1px solid #09090b;
  }

  .repo-tabs {
    flex: 0 0 auto;
    display: flex;
    align-items: center;
    gap: 18px;
    padding: 6px 20px 10px;
    overflow-x: auto;
  }

  .rtab {
    padding: 4px 0;
    border: none;
    background: transparent;
    color: #46464f;
    font-size: 9.5px;
    font-weight: 700;
    letter-spacing: 0.14em;
    cursor: pointer;
    white-space: nowrap;
    text-shadow:
      0 -1px 0 rgba(0, 0, 0, 0.95),
      0 0.75px 0 rgba(255, 255, 255, 0.14);
    transition: color 140ms ease, text-shadow 140ms ease;
  }

  .rtab:hover {
    color: #a1a1aa;
  }

  .rtab.active {
    color: #f4f4f5;
    text-shadow:
      0 0 3px rgba(244, 244, 245, 0.38),
      0 0 8px rgba(161, 161, 170, 0.2);
  }

  .git-body {
    flex: 1 1 auto;
    min-height: 0;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }

  .split-layout {
    flex: 1 1 auto;
    min-height: 0;
    display: flex;
    gap: 16px;
    padding: 2px 20px 18px;
    overflow: hidden;
  }

  .side-rail {
    width: 272px;
    flex: 0 0 272px;
    border: 1px solid #09090b;
    border-radius: 12px;
    background: #141417;
    box-shadow:
      inset 0 1px 2px rgba(0, 0, 0, 0.42),
      0 1px 0 rgba(255, 255, 255, 0.04);
    overflow-y: auto;
    display: flex;
    flex-direction: column;
    padding: 6px 0;
  }

  .side-rail.wide {
    width: 332px;
    flex: 0 0 332px;
  }

  .rail-section {
    padding: 8px 12px;
    display: flex;
    flex-direction: column;
    gap: 5px;
  }

  .rail-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 2px 2px 3px;
    font-size: 9px;
    font-weight: 700;
    letter-spacing: 0.15em;
    color: #46464f;
    text-shadow:
      0 -1px 0 rgba(0, 0, 0, 0.95),
      0 0.75px 0 rgba(255, 255, 255, 0.14);
  }

  .rail-btn {
    border: none;
    background: transparent;
    color: #52525b;
    font-size: 8.5px;
    font-weight: 700;
    letter-spacing: 0.12em;
    padding: 2px 3px;
    border-radius: 4px;
    cursor: pointer;
    text-shadow:
      0 -1px 0 rgba(0, 0, 0, 0.95),
      0 0.75px 0 rgba(255, 255, 255, 0.12);
    transition: color 140ms ease, text-shadow 140ms ease;
  }

  .rail-btn:hover:not(:disabled) {
    color: #e4e4e7;
    text-shadow:
      0 0 3px rgba(228, 228, 231, 0.34),
      0 0 7px rgba(161, 161, 170, 0.16);
  }

  .rail-btn.danger:hover:not(:disabled) {
    color: #f87171;
    text-shadow: 0 0 6px rgba(248, 113, 113, 0.32);
  }

  .rail-btn:disabled {
    opacity: 0.32;
    cursor: default;
  }

  .rail-empty {
    font-size: 11px;
    color: #3f3f46;
    padding: 2px 3px;
  }

  .file-row {
    display: flex;
    align-items: center;
    gap: 2px;
    border-radius: 6px;
    padding: 1px 4px;
    transition: background 120ms ease;
  }

  .file-row:hover {
    background: rgba(255, 255, 255, 0.035);
  }

  .file-row.selected {
    background: rgba(255, 255, 255, 0.065);
  }

  .file-pick {
    flex: 1 1 auto;
    min-width: 0;
    border: none;
    background: transparent;
    color: #a1a1aa;
    display: flex;
    align-items: center;
    gap: 7px;
    padding: 4px 2px;
    cursor: pointer;
    text-align: left;
    transition: color 120ms ease;
  }

  .file-row:hover .file-pick,
  .file-row.selected .file-pick {
    color: #e4e4e7;
  }

  .st-tag {
    width: 11px;
    font-size: 9.5px;
    font-weight: 700;
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    text-align: center;
    flex: 0 0 auto;
  }

  .f-path {
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    font-size: 11px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .row-ico {
    width: 19px;
    height: 19px;
    border: none;
    border-radius: 4px;
    background: transparent;
    color: #52525b;
    cursor: pointer;
    font-size: 13px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex: 0 0 auto;
    opacity: 0;
    transition: opacity 120ms ease, color 120ms ease;
  }

  .file-row:hover .row-ico,
  .file-row:focus-within .row-ico,
  .file-row.selected .row-ico {
    opacity: 1;
  }

  .row-ico:hover {
    color: #f4f4f5;
  }

  .row-ico.danger:hover {
    color: #f87171;
  }

  .commit-box {
    gap: 7px;
    padding-top: 12px;
  }

  .commit-btns {
    display: flex;
    align-items: center;
    gap: 14px;
    padding: 2px 2px 0;
  }

  .stash-create {
    display: flex;
    align-items: center;
    gap: 8px;
  }

  .stash-row {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 4px 2px;
    font-size: 11px;
  }

  .stash-info {
    flex: 1 1 auto;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 1px;
  }

  .stash-ref {
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    font-size: 10px;
    color: #a1a1aa;
  }

  .stash-msg {
    font-size: 10.5px;
    color: #52525b;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .main-pane {
    flex: 1 1 auto;
    min-width: 0;
    overflow-y: auto;
    padding: 0 2px 4px 0;
    display: flex;
    flex-direction: column;
    gap: 12px;
  }

  .pane-msg {
    padding: 44px 20px;
    text-align: center;
    color: #52525b;
    font-size: 12px;
  }

  .metal-input,
  .metal-textarea,
  .metal-select {
    width: 100%;
    padding: 7px 10px;
    border-radius: 7px;
    border: none;
    background: #101013;
    box-shadow: inset 0 1px 3px rgba(0, 0, 0, 0.52);
    color: #e4e4e7;
    font-size: 11.5px;
    outline: none;
    transition: background 120ms ease, box-shadow 120ms ease;
  }

  .metal-input::placeholder,
  .metal-textarea::placeholder {
    color: #46464f;
  }

  .metal-input:focus,
  .metal-textarea:focus,
  .metal-select:focus {
    background: #0d0d10;
    box-shadow: inset 0 1px 3px rgba(0, 0, 0, 0.65), 0 0 0 1px rgba(255, 255, 255, 0.08);
  }

  .metal-input.sm,
  .metal-select.sm {
    padding: 5px 8px;
    font-size: 11px;
  }

  .metal-select {
    width: auto;
    cursor: pointer;
    color: #a1a1aa;
  }

  .metal-textarea {
    resize: vertical;
    font-family: inherit;
    line-height: 1.5;
  }

  .chk-lbl {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font-size: 11px;
    color: #71717a;
    cursor: pointer;
    user-select: none;
    padding: 0 2px;
  }

  .chk-lbl input {
    accent-color: #a1a1aa;
  }

  /* Code Browser */
  .code-view {
    flex: 1 1 auto;
    min-height: 0;
    overflow-y: auto;
    padding: 2px 20px 24px;
    display: flex;
    flex-direction: column;
    gap: 12px;
  }

  .code-toolbar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    flex-wrap: wrap;
  }

  .breadcrumbs {
    display: flex;
    align-items: center;
    gap: 4px;
    flex-wrap: wrap;
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    font-size: 11.5px;
  }

  .crumb {
    border: none;
    background: transparent;
    color: #71717a;
    cursor: pointer;
    padding: 2px 4px;
    border-radius: 4px;
    transition: color 120ms ease;
  }

  .crumb:hover {
    color: #f4f4f5;
  }

  .crumb.current {
    color: #e4e4e7;
    cursor: default;
  }

  .crumb-sep {
    color: #3a3a42;
  }

  .code-ref-wrap {
    display: inline-flex;
    align-items: center;
    gap: 8px;
  }

  .ref-lbl {
    font-size: 9px;
    font-weight: 700;
    letter-spacing: 0.14em;
    color: #46464f;
    text-shadow:
      0 -1px 0 rgba(0, 0, 0, 0.95),
      0 0.75px 0 rgba(255, 255, 255, 0.14);
  }

  .tree-card,
  .code-file-card,
  .branches-table-card,
  .wt-create-card,
  .create-card,
  .checks-card {
    background: #141417;
    border: 1px solid #09090b;
    border-radius: 11px;
    overflow: hidden;
    box-shadow:
      inset 0 1px 2px rgba(0, 0, 0, 0.4),
      0 1px 0 rgba(255, 255, 255, 0.04);
  }

  .tree-row {
    width: 100%;
    padding: 8px 14px;
    border: none;
    background: transparent;
    color: #d4d4d8;
    display: grid;
    grid-template-columns: minmax(180px, 1.2fr) minmax(160px, 2fr) auto;
    gap: 14px;
    align-items: center;
    text-align: left;
    cursor: pointer;
    font-size: 11.5px;
    transition: background 120ms ease, color 120ms ease;
  }

  .tree-row:hover {
    background: rgba(255, 255, 255, 0.035);
    color: #f4f4f5;
  }

  .t-name {
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    display: inline-flex;
    align-items: center;
    gap: 8px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .t-ico.dir {
    color: #a1a1aa;
  }

  .t-ico.file {
    color: #52525b;
  }

  .t-msg {
    color: #63636e;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .t-date {
    color: #46464f;
    font-size: 11px;
    white-space: nowrap;
  }

  .code-file-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    padding: 10px 14px;
    background: #141417;
    border-bottom: 1px solid rgba(255, 255, 255, 0.05);
  }

  .cf-actions {
    display: flex;
    align-items: center;
    gap: 8px;
    flex: 0 0 auto;
  }

  .seg-toggle.compact .seg-btn {
    padding: 3px 8px;
    font-size: 9.5px;
  }

  .cf-left {
    display: flex;
    align-items: center;
    gap: 10px;
  }

  .cf-path {
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    font-size: 11.5px;
    color: #d4d4d8;
  }

  .cf-meta {
    font-size: 11px;
    color: #52525b;
  }

  .code-lines-wrap {
    overflow-x: auto;
    background: #101013;
  }

  .code-table {
    width: 100%;
    border-collapse: collapse;
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    font-size: 11.5px;
    line-height: 1.58;
  }

  .cl-num {
    width: 44px;
    min-width: 44px;
    padding: 0 10px;
    text-align: right;
    color: #3f3f46;
    user-select: none;
  }

  .cl-src {
    padding: 0 14px;
    color: #d4d4d8;
  }

  .cl-src pre {
    margin: 0;
    font: inherit;
    white-space: pre;
  }

  /* Commits & Compare */
  .commits-top,
  .gh-toolbar {
    flex: 0 0 auto;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 2px 20px 10px;
    flex-wrap: wrap;
  }

  .seg-toggle {
    display: inline-flex;
    align-items: center;
    gap: 12px;
  }

  .seg-btn {
    padding: 3px 0;
    border: none;
    background: transparent;
    color: #46464f;
    font-size: 9px;
    font-weight: 700;
    letter-spacing: 0.13em;
    cursor: pointer;
    text-shadow:
      0 -1px 0 rgba(0, 0, 0, 0.95),
      0 0.75px 0 rgba(255, 255, 255, 0.14);
    transition: color 140ms ease, text-shadow 140ms ease;
  }

  .seg-btn:hover {
    color: #a1a1aa;
  }

  .seg-btn.active {
    color: #f4f4f5;
    text-shadow:
      0 0 3px rgba(244, 244, 245, 0.38),
      0 0 8px rgba(161, 161, 170, 0.2);
  }

  .compare-controls {
    display: flex;
    align-items: center;
    gap: 10px;
    flex-wrap: wrap;
  }

  .compare-body {
    flex: 1 1 auto;
    overflow-y: auto;
    padding: 2px 20px 20px;
    display: flex;
    flex-direction: column;
    gap: 14px;
  }

  .commit-row {
    width: calc(100% - 12px);
    margin: 1px 6px;
    padding: 8px 10px;
    border: none;
    border-radius: 7px;
    background: transparent;
    color: #a1a1aa;
    text-align: left;
    cursor: pointer;
    display: flex;
    flex-direction: column;
    gap: 4px;
    transition: background 120ms ease, color 120ms ease;
  }

  .commit-row:hover {
    background: rgba(255, 255, 255, 0.035);
    color: #e4e4e7;
  }

  .commit-row.selected {
    background: rgba(255, 255, 255, 0.07);
    color: #f4f4f5;
  }

  .cr-top {
    display: flex;
    align-items: center;
    gap: 7px;
  }

  .cr-subj {
    flex: 1 1 auto;
    font-size: 11.5px;
    font-weight: 500;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .sha-pill {
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    font-size: 10.5px;
    color: #52525b;
    flex: 0 0 auto;
  }

  .sha-pill.lg {
    font-size: 11px;
    color: #71717a;
  }

  .cr-meta {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 10.5px;
    color: #52525b;
    flex-wrap: wrap;
  }

  .cr-meta code {
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    font-size: 10px;
    color: #71717a;
  }

  .cr-refs {
    display: flex;
    gap: 8px;
    flex-wrap: wrap;
  }

  .ref-pill {
    font-size: 9.5px;
    color: #7dd3fc;
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
  }

  .load-more-btn {
    margin: 8px 12px;
    padding: 6px;
    border: none;
    background: transparent;
    color: #52525b;
    font-size: 9px;
    font-weight: 700;
    letter-spacing: 0.14em;
    cursor: pointer;
    text-shadow:
      0 -1px 0 rgba(0, 0, 0, 0.95),
      0 0.75px 0 rgba(255, 255, 255, 0.12);
    transition: color 140ms ease, text-shadow 140ms ease;
  }

  .load-more-btn:hover {
    color: #e4e4e7;
    text-shadow:
      0 0 3px rgba(228, 228, 231, 0.34),
      0 0 7px rgba(161, 161, 170, 0.16);
  }

  .detail-head-card {
    background: #141417;
    border: 1px solid #09090b;
    border-radius: 11px;
    padding: 14px 16px;
    display: flex;
    flex-direction: column;
    gap: 8px;
    box-shadow:
      inset 0 1px 2px rgba(0, 0, 0, 0.4),
      0 1px 0 rgba(255, 255, 255, 0.04);
  }

  .dh-top {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 12px;
    flex-wrap: wrap;
  }

  .dh-title-wrap {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
  }

  .dh-top h3 {
    margin: 0;
    font-size: 14px;
    font-weight: 600;
    color: #f4f4f5;
  }

  .dh-actions {
    display: flex;
    align-items: center;
    gap: 12px;
    flex-wrap: wrap;
  }

  .commit-body {
    margin: 0;
    padding: 8px 10px;
    background: #101013;
    border-radius: 7px;
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    font-size: 11px;
    color: #a1a1aa;
    white-space: pre-wrap;
  }

  .dh-stats {
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: 11px;
    color: #71717a;
    flex-wrap: wrap;
  }

  .dh-stats code {
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    color: #d4d4d8;
  }

  .stat-add {
    color: #4ade80;
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
  }

  .stat-del {
    color: #f87171;
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
  }

  /* Worktrees & Branches Tab */
  .wt-page,
  .actions-page {
    flex: 1 1 auto;
    overflow-y: auto;
    padding: 2px 20px 28px;
    display: flex;
    flex-direction: column;
    gap: 14px;
  }

  .card-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 11px 14px 6px;
    font-size: 9px;
    font-weight: 700;
    letter-spacing: 0.15em;
    color: #46464f;
    text-shadow:
      0 -1px 0 rgba(0, 0, 0, 0.95),
      0 0.75px 0 rgba(255, 255, 255, 0.14);
  }

  .card-sub {
    font-weight: 500;
    letter-spacing: 0.04em;
    color: #52525b;
    text-shadow: none;
  }

  .wt-form-grid {
    padding: 6px 14px 12px;
    display: grid;
    grid-template-columns: auto repeat(3, minmax(140px, 1fr)) auto;
    gap: 10px;
    align-items: center;
  }

  .wt-toggle-col {
    display: inline-flex;
    align-items: center;
    gap: 10px;
  }

  .wt-grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(340px, 1fr));
    gap: 12px;
  }

  .wt-card {
    background: #141417;
    border: 1px solid #09090b;
    border-radius: 11px;
    padding: 12px 14px;
    display: flex;
    flex-direction: column;
    gap: 6px;
    box-shadow:
      inset 0 1px 2px rgba(0, 0, 0, 0.4),
      0 1px 0 rgba(255, 255, 255, 0.04);
  }

  .wt-card.active .wt-branch {
    color: #f4f4f5;
    text-shadow:
      0 0 3px rgba(244, 244, 245, 0.34),
      0 0 8px rgba(161, 161, 170, 0.16);
  }

  .wt-card-top {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }

  .wt-badges {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
  }

  .wt-branch {
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    font-size: 12.5px;
    font-weight: 600;
    color: #d4d4d8;
  }

  .wt-path {
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    font-size: 10.5px;
    color: #52525b;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .wt-card-actions {
    display: flex;
    align-items: center;
    gap: 12px;
    flex-wrap: wrap;
    margin-top: 4px;
  }

  .tag {
    font-size: 8.5px;
    font-weight: 700;
    letter-spacing: 0.12em;
  }

  .tag.muted {
    color: #52525b;
  }

  .tag.wt {
    color: #7dd3fc;
  }

  .tag.ok {
    color: #4ade80;
  }

  .tag.warn {
    color: #fbbf24;
  }

  .br-rows {
    display: flex;
    flex-direction: column;
    padding-bottom: 6px;
  }

  .br-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 7px 14px;
    flex-wrap: wrap;
    transition: background 120ms ease;
  }

  .br-row:hover {
    background: rgba(255, 255, 255, 0.025);
  }

  .br-left,
  .br-right {
    display: flex;
    align-items: center;
    gap: 10px;
    min-width: 0;
    flex-wrap: wrap;
  }

  .br-name {
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    font-size: 11.5px;
    color: #d4d4d8;
  }

  .br-name.current {
    color: #f4f4f5;
    font-weight: 600;
    text-shadow:
      0 0 3px rgba(244, 244, 245, 0.3),
      0 0 7px rgba(161, 161, 170, 0.14);
  }

  .br-subj,
  .br-date {
    font-size: 11px;
    color: #52525b;
  }

  /* GitHub PRs & Issues */
  .gh-gate,
  .center-empty {
    flex: 1 1 auto;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    padding: 36px 24px;
    text-align: center;
    color: #71717a;
  }

  .empty-card {
    max-width: 460px;
    background: #141417;
    border: 1px solid #09090b;
    border-radius: 12px;
    padding: 26px 28px;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 10px;
    box-shadow:
      inset 0 1px 2px rgba(0, 0, 0, 0.4),
      0 1px 0 rgba(255, 255, 255, 0.04);
  }

  .empty-kicker {
    font-size: 9px;
    font-weight: 700;
    letter-spacing: 0.16em;
    color: #46464f;
    text-shadow:
      0 -1px 0 rgba(0, 0, 0, 0.95),
      0 0.75px 0 rgba(255, 255, 255, 0.14);
  }

  .gh-gate h3,
  .empty-card h3 {
    margin: 0;
    color: #e4e4e7;
    font-size: 15px;
    font-weight: 600;
  }

  .gh-gate p,
  .empty-card p {
    margin: 4px 0 10px;
    font-size: 12px;
    line-height: 1.6;
    max-width: 440px;
  }

  .gh-gate code,
  .empty-card code {
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    color: #d4d4d8;
  }

  .create-card {
    margin: 0 20px 12px;
    flex: 0 0 auto;
  }

  .create-card .form-row,
  .create-card textarea,
  .create-card > .metal-input {
    margin: 8px 14px 0;
    width: calc(100% - 28px);
  }

  .create-card .form-row {
    display: flex;
    gap: 8px;
  }

  .create-card .form-row.two > * {
    flex: 1 1 0;
  }

  .form-foot {
    display: flex;
    align-items: center;
    justify-content: flex-end;
    gap: 14px;
    padding: 10px 14px 12px;
  }

  .st-pill {
    font-size: 9px;
    font-weight: 700;
    letter-spacing: 0.1em;
    flex: 0 0 auto;
  }

  .st-pill.iss-open {
    color: #4ade80;
  }

  .st-pill.iss-closed {
    color: #c084fc;
  }

  .mini-ck {
    font-size: 9.5px;
    font-weight: 700;
    letter-spacing: 0.06em;
  }

  .merge-bar {
    display: flex;
    align-items: center;
    gap: 12px;
    padding-top: 6px;
    flex-wrap: wrap;
  }

  .subtabs {
    display: flex;
    gap: 16px;
    padding-top: 4px;
  }

  .stab {
    border: none;
    background: transparent;
    color: #46464f;
    font-size: 9px;
    font-weight: 700;
    letter-spacing: 0.13em;
    padding: 3px 0;
    cursor: pointer;
    text-shadow:
      0 -1px 0 rgba(0, 0, 0, 0.95),
      0 0.75px 0 rgba(255, 255, 255, 0.14);
    transition: color 140ms ease, text-shadow 140ms ease;
  }

  .stab:hover {
    color: #a1a1aa;
  }

  .stab.active {
    color: #f4f4f5;
    text-shadow:
      0 0 3px rgba(244, 244, 245, 0.38),
      0 0 8px rgba(161, 161, 170, 0.2);
  }

  .checks-list {
    padding: 4px 14px 10px;
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .check-row {
    display: flex;
    align-items: center;
    gap: 10px;
    font-size: 11.5px;
    color: #d4d4d8;
  }

  .check-name {
    flex: 1 1 auto;
  }

  .md-card {
    background: #141417;
    border: 1px solid #09090b;
    border-radius: 11px;
    padding: 12px 16px;
    box-shadow:
      inset 0 1px 2px rgba(0, 0, 0, 0.4),
      0 1px 0 rgba(255, 255, 255, 0.04);
  }

  .md-author {
    font-size: 10.5px;
    color: #52525b;
    margin-bottom: 8px;
  }

  .md-body {
    font-size: 12.5px;
    line-height: 1.62;
    color: #d4d4d8;
  }

  .md-body :global(pre) {
    background: #101013;
    padding: 10px 12px;
    border-radius: 7px;
    overflow-x: auto;
  }

  .md-body :global(code) {
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    font-size: 11.5px;
  }

  .comment-form {
    background: #141417;
    border: 1px solid #09090b;
    border-radius: 11px;
    padding: 12px 14px 4px;
    box-shadow:
      inset 0 1px 2px rgba(0, 0, 0, 0.4),
      0 1px 0 rgba(255, 255, 255, 0.04);
  }

  /* Sleek dark scrollbars */
  .side-rail::-webkit-scrollbar,
  .main-pane::-webkit-scrollbar,
  .code-view::-webkit-scrollbar,
  .compare-body::-webkit-scrollbar,
  .wt-page::-webkit-scrollbar,
  .actions-page::-webkit-scrollbar,
  .code-lines-wrap::-webkit-scrollbar,
  .repo-tabs::-webkit-scrollbar {
    width: 5px;
    height: 5px;
  }

  .side-rail::-webkit-scrollbar-track,
  .main-pane::-webkit-scrollbar-track,
  .code-view::-webkit-scrollbar-track,
  .compare-body::-webkit-scrollbar-track,
  .wt-page::-webkit-scrollbar-track,
  .actions-page::-webkit-scrollbar-track,
  .code-lines-wrap::-webkit-scrollbar-track,
  .repo-tabs::-webkit-scrollbar-track {
    background: transparent;
  }

  .side-rail::-webkit-scrollbar-thumb,
  .main-pane::-webkit-scrollbar-thumb,
  .code-view::-webkit-scrollbar-thumb,
  .compare-body::-webkit-scrollbar-thumb,
  .wt-page::-webkit-scrollbar-thumb,
  .actions-page::-webkit-scrollbar-thumb,
  .code-lines-wrap::-webkit-scrollbar-thumb,
  .repo-tabs::-webkit-scrollbar-thumb {
    background: #27272a;
    border-radius: 3px;
  }

  .side-rail::-webkit-scrollbar-thumb:hover,
  .main-pane::-webkit-scrollbar-thumb:hover,
  .code-view::-webkit-scrollbar-thumb:hover,
  .compare-body::-webkit-scrollbar-thumb:hover,
  .wt-page::-webkit-scrollbar-thumb:hover,
  .actions-page::-webkit-scrollbar-thumb:hover,
  .code-lines-wrap::-webkit-scrollbar-thumb:hover,
  .repo-tabs::-webkit-scrollbar-thumb:hover {
    background: #3f3f46;
  }
</style>
