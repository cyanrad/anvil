<script lang="ts">
  import { tick, untrack } from 'svelte';
  import {
    CreateWorktree,
    GetRepoInfo,
    ListBranches,
    ListWorktrees,
    Push,
    StashAndSwitchBranch,
    SwitchBranch,
  } from '../bindings/cardivore/internal/git/service.js';
  import type {
    BranchInfo,
    DirtyFile,
    RepoInfo,
    WorktreeInfo,
  } from '../bindings/cardivore/internal/git/models.js';
  import {
    fileStatusMeta,
    isSamePath,
    sanitizeBranchInput,
    selectRecentBranches,
  } from './gitMeta.js';

  let {
    projectId,
    workDir = '',
    disabled = false,
    disabledReason = '',
    compact = false,
    etched = false,
    align = 'left',
    dropUp = false,
    visible = true,
    warnWorktreeSwitch = false,
    revision = 0,
    onWorkDirChange,
    onRepoInfo,
    onReturnFocus,
  }: {
    projectId: string | null;
    workDir?: string;
    disabled?: boolean;
    disabledReason?: string;
    compact?: boolean;
    etched?: boolean;
    align?: 'left' | 'right';
    dropUp?: boolean;
    visible?: boolean;
    warnWorktreeSwitch?: boolean;
    revision?: number;
    onWorkDirChange?: (nextWorkDir: string, branch: string) => void;
    onRepoInfo?: (info: RepoInfo | null) => void;
    onReturnFocus?: () => void;
  } = $props();

  let repoInfo = $state<RepoInfo | null>(null);
  let branches = $state<BranchInfo[]>([]);
  let worktrees = $state<WorktreeInfo[]>([]);
  let popoverOpen = $state(false);
  let loadingLists = $state(false);
  let expandedWtPath = $state<string | null>(null);
  let branchQuery = $state('');
  let actionBusy = $state(false);
  let actionMessage = $state('');
  let actionError = $state('');

  // Inline Create Worktree state
  let createWtOpen = $state(false);
  let newWtBranch = $state('');
  let newWtCreateBranch = $state(true);
  let newWtBaseRef = $state('');
  let basePickerOpen = $state(false);
  let baseQuery = $state('');
  let existingWtQuery = $state('');
  let creatingWt = $state(false);

  // Warning modal state for dirty branch or worktree switch
  interface DirtyBranchWarning {
    kind: 'branch';
    targetWorkDir: string;
    isActiveWorktree: boolean;
    targetBranch: string;
    createNew: boolean;
    baseRef: string;
    dirtyFiles: DirtyFile[];
  }
  interface ExistingWorktreeWarning {
    kind: 'existing-wt';
    targetBranch: string;
    existingPath: string;
  }
  interface WorktreeSwitchWarning {
    kind: 'worktree';
    targetWorktree: WorktreeInfo;
    currentChangedCount: number;
  }
  type SwitchWarning = DirtyBranchWarning | ExistingWorktreeWarning | WorktreeSwitchWarning;

  let warning = $state<SwitchWarning | null>(null);
  let warningBusy = $state(false);
  let warningBackdropDown = false;

  let shellEl: HTMLDivElement | undefined = $state();
  let popoverEl: HTMLDivElement | undefined = $state();
  let branchInputEl: HTMLInputElement | undefined = $state();
  let newWtInputEl: HTMLInputElement | undefined = $state();
  let baseInputEl: HTMLInputElement | undefined = $state();
  let existingWtInputEl: HTMLInputElement | undefined = $state();
  let fetchSeq = 0;

  const sanitizedQueryBranch = $derived(sanitizeBranchInput(branchQuery));
  const canQuickCreateBranch = $derived(
    sanitizedQueryBranch.length > 0 &&
      !branches.some((b) => !b.isRemote && b.name.toLowerCase() === sanitizedQueryBranch.toLowerCase()),
  );
  const currentWorktree = $derived(
    worktrees.find((wt) => isSamePath(wt.path, workDir || repoInfo?.workDir || repoInfo?.mainWorktree)) ??
      worktrees[0] ??
      null,
  );

  const localBranches = $derived(branches.filter((b) => !b.isRemote));
  const filteredBaseBranches = $derived.by(() => {
    const q = baseQuery.trim().toLowerCase();
    if (!q) return localBranches.slice(0, 5);
    return localBranches.filter((b) => b.name.toLowerCase().includes(q));
  });
  const availableExistingBranches = $derived.by(() => {
    const free = branches.filter((b) => !b.isRemote && !b.worktreePath);
    const q = existingWtQuery.trim().toLowerCase();
    if (!q) return free.slice(0, 3);
    return free.filter((b) => b.name.toLowerCase().includes(q));
  });
  const canSubmitWorktree = $derived(
    !creatingWt &&
      (newWtCreateBranch
        ? sanitizeBranchInput(newWtBranch).length > 0
        : newWtBranch.trim().length > 0),
  );

  const worktreeTargetDir = (wt: WorktreeInfo): string => (wt.isMain ? '' : wt.path);

  const isWorktreeActive = (wt: WorktreeInfo): boolean =>
    isSamePath(wt.path, currentWorktree?.path || repoInfo?.workDir);

  const refreshRepoInfo = async (pid: string | null, wd: string): Promise<void> => {
    const seq = ++fetchSeq;
    if (!pid) {
      repoInfo = null;
      onRepoInfo?.(null);
      return;
    }
    try {
      const info = await GetRepoInfo(pid, wd);
      if (seq !== fetchSeq) return;
      repoInfo = info ?? null;
      onRepoInfo?.(repoInfo);
    } catch {
      if (seq !== fetchSeq) return;
      repoInfo = null;
      onRepoInfo?.(null);
    }
  };

  const refreshPopoverData = async (): Promise<void> => {
    if (!projectId) return;
    loadingLists = true;
    actionError = '';
    try {
      const [info, brs, wts] = await Promise.all([
        GetRepoInfo(projectId, workDir),
        ListBranches(projectId, workDir),
        ListWorktrees(projectId),
      ]);
      repoInfo = info ?? null;
      onRepoInfo?.(repoInfo);
      branches = brs ?? [];
      worktrees = wts ?? [];
    } catch (err) {
      actionError = err instanceof Error ? err.message : String(err);
    } finally {
      loadingLists = false;
    }
  };

  $effect(() => {
    const pid = projectId;
    const wd = workDir;
    void revision;
    untrack(() => {
      void refreshRepoInfo(pid, wd);
    });
  });

  // Collapse popover if the parent hides or disables the selector.
  $effect(() => {
    if ((!visible || disabled) && popoverOpen) {
      popoverOpen = false;
      createWtOpen = false;
      basePickerOpen = false;
      expandedWtPath = null;
      branchQuery = '';
    }
  });

  const togglePopover = (): void => {
    if (disabled || !visible) return;
    const next = !popoverOpen;
    popoverOpen = next;
    actionError = '';
    actionMessage = '';
    if (next) {
      branchQuery = '';
      expandedWtPath = null;
      createWtOpen = false;
      basePickerOpen = false;
      void refreshPopoverData();
    } else {
      expandedWtPath = null;
      createWtOpen = false;
      basePickerOpen = false;
    }
  };

  const closePopover = (returnFocus = false): void => {
    popoverOpen = false;
    createWtOpen = false;
    basePickerOpen = false;
    expandedWtPath = null;
    branchQuery = '';
    if (returnFocus) {
      onReturnFocus?.();
    }
  };

  const toggleCreateWorktree = async (): Promise<void> => {
    const next = !createWtOpen;
    createWtOpen = next;
    basePickerOpen = false;
    baseQuery = '';
    existingWtQuery = '';
    actionError = '';
    if (next) {
      expandedWtPath = null;
      branchQuery = '';
      newWtBranch = '';
      newWtBaseRef = repoInfo?.branch || '';
      await tick();
      if (newWtCreateBranch) {
        newWtInputEl?.focus();
      } else {
        existingWtInputEl?.focus();
      }
    }
  };

  const switchWorktreeMode = async (createNew: boolean): Promise<void> => {
    newWtCreateBranch = createNew;
    newWtBranch = '';
    basePickerOpen = false;
    baseQuery = '';
    existingWtQuery = '';
    actionError = '';
    await tick();
    if (createNew) {
      newWtInputEl?.focus();
    } else {
      existingWtInputEl?.focus();
    }
  };

  const toggleBasePicker = async (): Promise<void> => {
    const next = !basePickerOpen;
    basePickerOpen = next;
    baseQuery = '';
    if (next) {
      await tick();
      baseInputEl?.focus();
    }
  };

  const toggleWorktreeBranches = async (wt: WorktreeInfo): Promise<void> => {
    if (actionBusy) return;
    if (expandedWtPath && isSamePath(expandedWtPath, wt.path)) {
      expandedWtPath = null;
      branchQuery = '';
      return;
    }
    createWtOpen = false;
    basePickerOpen = false;
    expandedWtPath = wt.path;
    branchQuery = '';
    actionError = '';
    await tick();
    branchInputEl?.focus();
  };

  const handleWindowMouseDown = (e: MouseEvent): void => {
    if (popoverOpen && !warning && shellEl && !shellEl.contains(e.target as Node)) {
      closePopover();
    }
  };

  const handleWindowKeydown = (e: KeyboardEvent): void => {
    if (e.key === 'Escape') {
      if (warning && !warningBusy) {
        e.preventDefault();
        warning = null;
      } else if (popoverOpen) {
        e.preventDefault();
        if (basePickerOpen) {
          basePickerOpen = false;
          baseQuery = '';
          popoverEl?.focus();
        } else if (createWtOpen) {
          createWtOpen = false;
          popoverEl?.focus();
        } else if (expandedWtPath) {
          expandedWtPath = null;
          branchQuery = '';
          popoverEl?.focus();
        } else {
          closePopover(true);
        }
      }
    }
  };

  const handleBranchInputKeydown = (
    e: KeyboardEvent,
    wt: WorktreeInfo,
    choices: { local: BranchInfo[]; remote: BranchInfo[] },
  ): void => {
    if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      if (branchQuery !== '') {
        branchQuery = '';
      } else {
        expandedWtPath = null;
        popoverEl?.focus();
      }
      return;
    }
    if (e.key === 'Enter') {
      e.preventDefault();
      // Enter switches only to an existing matching branch; creating a new branch requires clicking +.
      const first = choices.local[0] ?? choices.remote[0];
      if (first) {
        void attemptSwitchBranch(wt, first.name, false, '');
      }
    }
  };

  const selectWorktree = (wt: WorktreeInfo): void => {
    const activeDir = workDir || repoInfo?.workDir || repoInfo?.mainWorktree || '';
    if (isSamePath(wt.path, activeDir)) {
      void toggleWorktreeBranches(wt);
      return;
    }
    if (warnWorktreeSwitch && repoInfo?.dirty) {
      warning = {
        kind: 'worktree',
        targetWorktree: wt,
        currentChangedCount: repoInfo.changedCount,
      };
      return;
    }
    applyWorktreeSelection(wt);
  };

  const applyWorktreeSelection = (wt: WorktreeInfo): void => {
    const nextDir = worktreeTargetDir(wt);
    onWorkDirChange?.(nextDir, wt.branch);
    warning = null;
    closePopover(true);
  };

  const finalizeBranchSwitch = async (
    targetWorkDir: string,
    isActive: boolean,
    nextBranch: string,
  ): Promise<void> => {
    if (!projectId) return;
    if (isActive) {
      await refreshRepoInfo(projectId, targetWorkDir);
      onWorkDirChange?.(targetWorkDir, nextBranch);
      closePopover(true);
    } else {
      expandedWtPath = null;
      branchQuery = '';
      await refreshPopoverData();
    }
  };

  const attemptSwitchBranch = async (
    wt: WorktreeInfo,
    branchName: string,
    createNew = false,
    baseRef = '',
  ): Promise<void> => {
    if (!projectId || actionBusy) return;
    const targetDir = worktreeTargetDir(wt);
    const active = isWorktreeActive(wt);
    if (!createNew && branchName === wt.branch) {
      expandedWtPath = null;
      branchQuery = '';
      return;
    }
    actionBusy = true;
    actionError = '';
    actionMessage = '';
    popoverEl?.focus();
    try {
      const res = await SwitchBranch(projectId, targetDir, branchName, createNew, baseRef, false);
      if (res.existingWorktreePath) {
        warning = {
          kind: 'existing-wt',
          targetBranch: branchName,
          existingPath: res.existingWorktreePath,
        };
        return;
      }
      if (res.blockedByDirty) {
        warning = {
          kind: 'branch',
          targetWorkDir: targetDir,
          isActiveWorktree: active,
          targetBranch: branchName,
          createNew,
          baseRef,
          dirtyFiles: res.dirtyFiles ?? [],
        };
        return;
      }
      if (res.switched) {
        await finalizeBranchSwitch(targetDir, active, res.branch);
      }
    } catch (err) {
      actionError = err instanceof Error ? err.message : String(err);
    } finally {
      actionBusy = false;
    }
  };

  const confirmStashAndSwitch = async (): Promise<void> => {
    if (!projectId || !warning || warning.kind !== 'branch' || warningBusy) return;
    const { targetWorkDir, isActiveWorktree, targetBranch, createNew, baseRef } = warning;
    warningBusy = true;
    actionError = '';
    try {
      const res = await StashAndSwitchBranch(
        projectId,
        targetWorkDir,
        targetBranch,
        createNew,
        baseRef,
      );
      if (res.switched) {
        warning = null;
        await finalizeBranchSwitch(targetWorkDir, isActiveWorktree, res.branch);
      }
    } catch (err) {
      actionError = err instanceof Error ? err.message : String(err);
      warning = null;
    } finally {
      warningBusy = false;
    }
  };

  const confirmForceSwitch = async (): Promise<void> => {
    if (!projectId || !warning || warning.kind !== 'branch' || warningBusy) return;
    const { targetWorkDir, isActiveWorktree, targetBranch, createNew, baseRef } = warning;
    warningBusy = true;
    actionError = '';
    try {
      const res = await SwitchBranch(
        projectId,
        targetWorkDir,
        targetBranch,
        createNew,
        baseRef,
        true,
      );
      if (res.switched) {
        warning = null;
        await finalizeBranchSwitch(targetWorkDir, isActiveWorktree, res.branch);
      }
    } catch (err) {
      actionError = err instanceof Error ? err.message : String(err);
      warning = null;
    } finally {
      warningBusy = false;
    }
  };

  const confirmCreateWorktreeInstead = async (): Promise<void> => {
    if (!projectId || !warning || warning.kind !== 'branch' || warningBusy) return;
    warningBusy = true;
    actionError = '';
    try {
      const wt = await CreateWorktree(projectId, {
        branchName: warning.targetBranch,
        createNewBranch: warning.createNew,
        baseRef: warning.baseRef,
        customPath: '',
      });
      warning = null;
      onWorkDirChange?.(wt.path, wt.branch);
      closePopover(true);
    } catch (err) {
      actionError = err instanceof Error ? err.message : String(err);
      warning = null;
    } finally {
      warningBusy = false;
    }
  };

  const confirmJumpToExistingWorktree = (): void => {
    const w = warning;
    if (!w || w.kind !== 'existing-wt') return;
    const match = worktrees.find((wt) => isSamePath(wt.path, w.existingPath));
    const nextDir = match?.isMain ? '' : w.existingPath;
    onWorkDirChange?.(nextDir, w.targetBranch);
    warning = null;
    closePopover(true);
  };

  const handleCreateWorktree = async (e: Event): Promise<void> => {
    e.preventDefault();
    if (!projectId || creatingWt) return;
    const cleanBranch = newWtCreateBranch ? sanitizeBranchInput(newWtBranch) : newWtBranch.trim();
    if (!cleanBranch) {
      actionError = 'Enter a branch name for the worktree.';
      return;
    }
    creatingWt = true;
    actionError = '';
    popoverEl?.focus();
    try {
      const created = await CreateWorktree(projectId, {
        branchName: cleanBranch,
        createNewBranch: newWtCreateBranch,
        baseRef: newWtBaseRef.trim(),
        customPath: '',
      });
      newWtBranch = '';
      createWtOpen = false;
      basePickerOpen = false;
      onWorkDirChange?.(created.path, created.branch);
      closePopover(true);
    } catch (err) {
      actionError = err instanceof Error ? err.message : String(err);
    } finally {
      creatingWt = false;
    }
  };

  const handleQuickPush = async (): Promise<void> => {
    if (!projectId || actionBusy) return;
    actionBusy = true;
    actionError = '';
    actionMessage = '';
    popoverEl?.focus();
    try {
      const res = await Push(projectId, workDir, repoInfo?.defaultRemote || '', repoInfo?.branch || '', false, false);
      actionMessage = res.summary || 'Pushed successfully';
      await refreshRepoInfo(projectId, workDir);
    } catch (err) {
      actionError = err instanceof Error ? err.message : String(err);
    } finally {
      actionBusy = false;
    }
  };
</script>

<svelte:window onmousedown={handleWindowMouseDown} onkeydown={handleWindowKeydown} />

{#if repoInfo?.isGitRepo}
  <div
    class="git-selector"
    class:compact
    class:etched
    class:open-state={visible}
    aria-hidden={!visible}
    bind:this={shellEl}
  >
    <button
      type="button"
      class="branch-trigger"
      class:is-worktree={repoInfo.isWorktree}
      class:is-dirty={repoInfo.dirty}
      class:active={popoverOpen}
      {disabled}
      tabindex={visible ? 0 : -1}
      title={disabled && disabledReason
        ? disabledReason
        : `${repoInfo.isWorktree ? 'Worktree' : 'Branch'}: ${repoInfo.branch}`}
      onmousedown={(e) => e.preventDefault()}
      onclick={togglePopover}
    >
      <svg class="branch-icon" viewBox="0 0 14 14" fill="none" aria-hidden="true">
        <circle cx="4" cy="3.2" r="1.5" stroke="currentColor" stroke-width="1.25" />
        <circle cx="4" cy="10.8" r="1.5" stroke="currentColor" stroke-width="1.25" />
        <circle cx="10.2" cy="5.2" r="1.5" stroke="currentColor" stroke-width="1.25" />
        <path d="M4 4.7V9.3M4 8.5C4 6.6 10.2 7.5 10.2 6.7" stroke="currentColor" stroke-width="1.25" stroke-linecap="round" />
      </svg>

      <span class="branch-name">{repoInfo.branch || 'HEAD'}</span>

      <svg class="trigger-chev" class:flipped={popoverOpen} viewBox="0 0 12 12" fill="none" aria-hidden="true">
        <path d="M3 4.5L6 7.5L9 4.5" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round" />
      </svg>
    </button>

    {#if popoverOpen}
      <div
        class="git-popover"
        class:align-right={align === 'right'}
        class:drop-up={dropUp}
        role="dialog"
        tabindex="-1"
        aria-label="Git worktrees and branches"
        bind:this={popoverEl}
      >
        {#if actionError}
          <div class="pop-alert err">{actionError}</div>
        {/if}
        {#if actionMessage}
          <div class="pop-alert ok">{actionMessage}</div>
        {/if}

        <div class="pop-section">
          <div class="sec-row">
            <span class="sec-label">WORKTREES</span>
            <button
              type="button"
              class="led-plus-btn"
              class:open={createWtOpen}
              aria-label={createWtOpen ? 'Close new worktree form' : 'Create new worktree'}
              title={createWtOpen ? 'Close' : 'New worktree'}
              onclick={() => void toggleCreateWorktree()}
            >
              <svg viewBox="0 0 12 12" fill="none" aria-hidden="true">
                <line class="groove" x1="6" y1="2" x2="6" y2="10" />
                <line class="groove" x1="2" y1="6" x2="10" y2="6" />
                <line class="leds leds-plus" x1="6" y1="2" x2="6" y2="10" />
                <line class="leds leds-plus" x1="2" y1="6" x2="10" y2="6" />
              </svg>
            </button>
          </div>

          {#if createWtOpen}
            <form class="wt-form" onsubmit={handleCreateWorktree}>
              <div class="wt-mode-row">
                <button
                  type="button"
                  class="mode-tab"
                  class:active={newWtCreateBranch}
                  onclick={() => void switchWorktreeMode(true)}
                >
                  New branch
                </button>
                <button
                  type="button"
                  class="mode-tab"
                  class:active={!newWtCreateBranch}
                  onclick={() => void switchWorktreeMode(false)}
                >
                  Existing branch
                </button>
              </div>

              {#if newWtCreateBranch}
                <input
                  bind:this={newWtInputEl}
                  type="text"
                  class="flat-input"
                  placeholder="feat/new-worktree-branch"
                  bind:value={newWtBranch}
                  disabled={creatingWt}
                />

                <div class="wt-create-foot">
                  <div class="wt-base-slot">
                    <span class="etched-kicker">FROM</span>
                    <button
                      type="button"
                      class="inline-branch-btn"
                      class:open={basePickerOpen}
                      disabled={creatingWt}
                      onclick={() => void toggleBasePicker()}
                    >
                      <span class="wt-branch-name">{newWtBaseRef || repoInfo.branch || 'HEAD'}</span>
                      <svg class="mini-chev" class:flipped={basePickerOpen} viewBox="0 0 12 12" fill="none" aria-hidden="true">
                        <path d="M3 4.5L6 7.5L9 4.5" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round" />
                      </svg>
                    </button>
                  </div>

                  <button type="submit" class="create-text-btn" disabled={!canSubmitWorktree}>
                    {creatingWt ? 'CREATING...' : 'CREATE'}
                  </button>
                </div>

                {#if basePickerOpen}
                  <div class="inline-picker">
                    <input
                      bind:this={baseInputEl}
                      type="text"
                      class="flat-input compact-input"
                      placeholder="Filter base branch..."
                      bind:value={baseQuery}
                      onkeydown={(e) => {
                        if (e.key === 'Escape') {
                          e.preventDefault();
                          e.stopPropagation();
                          if (baseQuery !== '') {
                            baseQuery = '';
                          } else {
                            basePickerOpen = false;
                            newWtInputEl?.focus();
                          }
                        } else if (e.key === 'Enter') {
                          e.preventDefault();
                          const first = filteredBaseBranches[0];
                          if (first) {
                            newWtBaseRef = first.name;
                            basePickerOpen = false;
                            baseQuery = '';
                            newWtInputEl?.focus();
                          }
                        }
                      }}
                    />
                    <div class="branch-list">
                      {#each filteredBaseBranches as b (b.name)}
                        <button
                          type="button"
                          class="br-row"
                          class:active={b.name === (newWtBaseRef || repoInfo.branch)}
                          onclick={() => {
                            newWtBaseRef = b.name;
                            basePickerOpen = false;
                            baseQuery = '';
                            newWtInputEl?.focus();
                          }}
                        >
                          <span class="br-name">{b.name}</span>
                        </button>
                      {/each}
                    </div>
                  </div>
                {/if}
              {:else}
                <div class="wt-existing-row">
                  <input
                    bind:this={existingWtInputEl}
                    type="text"
                    class="flat-input"
                    placeholder="Search branch..."
                    bind:value={existingWtQuery}
                    disabled={creatingWt}
                    onkeydown={(e) => {
                      if (e.key === 'Escape') {
                        e.preventDefault();
                        e.stopPropagation();
                        if (existingWtQuery !== '') {
                          existingWtQuery = '';
                        } else {
                          createWtOpen = false;
                          popoverEl?.focus();
                        }
                      } else if (e.key === 'Enter') {
                        e.preventDefault();
                        const first = availableExistingBranches[0];
                        if (first) {
                          newWtBranch = first.name;
                        }
                      }
                    }}
                  />
                  <button type="submit" class="create-text-btn" disabled={!canSubmitWorktree}>
                    {creatingWt ? 'CREATING...' : 'CREATE'}
                  </button>
                </div>

                {#if availableExistingBranches.length > 0}
                  <div class="branch-list">
                    {#each availableExistingBranches as b (b.name)}
                      <button
                        type="button"
                        class="br-row"
                        class:active={newWtBranch === b.name}
                        disabled={creatingWt}
                        onclick={() => (newWtBranch = b.name)}
                      >
                        <span class="br-name">{b.name}</span>
                      </button>
                    {/each}
                  </div>
                {/if}
              {/if}
            </form>
          {:else}
            <div class="wt-list">
              {#each worktrees as wt (wt.path)}
                {@const active = isWorktreeActive(wt)}
                {@const branchOpen = expandedWtPath !== null && isSamePath(expandedWtPath, wt.path)}
                {@const wtBranches = branchOpen
                  ? selectRecentBranches(branches, wt.branch || '', branchQuery, 3)
                  : { local: [], remote: [] }}
                <div class="wt-group">
                  <div class="wt-row" class:active class:branch-open={branchOpen}>
                    <button
                      type="button"
                      class="wt-select"
                      disabled={actionBusy}
                      title={wt.isMain ? 'Main repository' : wt.path}
                      onclick={() => selectWorktree(wt)}
                    >
                      <span class="wt-label" class:is-main={wt.isMain}>
                        {wt.isMain ? 'MAIN' : wt.name}
                      </span>
                    </button>

                    <button
                      type="button"
                      class="wt-branch-btn"
                      class:open={branchOpen}
                      disabled={actionBusy}
                      title="Switch branch for this worktree"
                      onclick={() => void toggleWorktreeBranches(wt)}
                    >
                      <svg class="mini-branch-icon" viewBox="0 0 14 14" fill="none" aria-hidden="true">
                        <circle cx="4" cy="3.2" r="1.5" stroke="currentColor" stroke-width="1.3" />
                        <circle cx="4" cy="10.8" r="1.5" stroke="currentColor" stroke-width="1.3" />
                        <circle cx="10.2" cy="5.2" r="1.5" stroke="currentColor" stroke-width="1.3" />
                        <path d="M4 4.7V9.3M4 8.5C4 6.6 10.2 7.5 10.2 6.7" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" />
                      </svg>
                      <span class="wt-branch-name">{wt.branch || wt.headSha}</span>
                      <svg class="mini-chev" class:flipped={branchOpen} viewBox="0 0 12 12" fill="none" aria-hidden="true">
                        <path d="M3 4.5L6 7.5L9 4.5" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round" />
                      </svg>
                    </button>
                  </div>

                  {#if branchOpen}
                    <div class="wt-branch-tray">
                      <div class="branch-search-row">
                        <input
                          bind:this={branchInputEl}
                          type="text"
                          class="branch-search"
                          placeholder="Search branch..."
                          bind:value={branchQuery}
                          disabled={actionBusy}
                          onkeydown={(e) => handleBranchInputKeydown(e, wt, wtBranches)}
                        />
                        <button
                          type="button"
                          class="led-plus-btn branch-create-btn"
                          class:ready={canQuickCreateBranch}
                          disabled={!canQuickCreateBranch || actionBusy}
                          aria-label={canQuickCreateBranch ? `Create branch ${sanitizedQueryBranch}` : 'Create branch'}
                          title={canQuickCreateBranch ? `Create branch "${sanitizedQueryBranch}"` : 'Type a new branch name to create'}
                          onclick={() => void attemptSwitchBranch(wt, sanitizedQueryBranch, true, '')}
                        >
                          <svg viewBox="0 0 12 12" fill="none" aria-hidden="true">
                            <line class="groove" x1="6" y1="2" x2="6" y2="10" />
                            <line class="groove" x1="2" y1="6" x2="10" y2="6" />
                            <line class="leds leds-plus" x1="6" y1="2" x2="6" y2="10" />
                            <line class="leds leds-plus" x1="2" y1="6" x2="10" y2="6" />
                          </svg>
                        </button>
                      </div>

                      {#if loadingLists && branches.length === 0}
                        <span class="branch-sync">Syncing...</span>
                      {:else if wtBranches.local.length > 0 || wtBranches.remote.length > 0}
                        <div class="branch-list">
                          {#each wtBranches.local as b (b.name)}
                            <button
                              type="button"
                              class="br-row"
                              class:active={b.name === wt.branch}
                              disabled={actionBusy}
                              title={b.commitSubject ? `${b.name} — ${b.commitSubject}` : b.name}
                              onclick={() => void attemptSwitchBranch(wt, b.name, false, '')}
                            >
                              <span class="br-name">{b.name}</span>
                              {#if b.worktreePath && !isSamePath(b.worktreePath, wt.path)}
                                <span class="mini-tag wt" title={`Checked out in ${b.worktreePath}`}>WT</span>
                              {/if}
                            </button>
                          {/each}

                          {#each wtBranches.remote.slice(0, branchQuery.trim() ? 10 : 3) as b (b.name)}
                            <button
                              type="button"
                              class="br-row"
                              disabled={actionBusy}
                              title={b.commitSubject ? `${b.name} — ${b.commitSubject}` : b.name}
                              onclick={() => void attemptSwitchBranch(wt, b.name, false, '')}
                            >
                              <span class="br-name">{b.name}</span>
                              <span class="mini-tag muted">REMOTE</span>
                            </button>
                          {/each}
                        </div>
                      {/if}
                    </div>
                  {/if}
                </div>
              {/each}
            </div>
          {/if}
        </div>

        {#if !createWtOpen && (repoInfo.remotes?.length ?? 0) > 0}
          <div class="pop-foot">
            <button
              type="button"
              class="foot-btn"
              disabled={actionBusy}
              onclick={() => void handleQuickPush()}
            >
              {actionBusy ? 'PUSHING...' : `PUSH${repoInfo.ahead > 0 ? ` (↑${repoInfo.ahead})` : ''}`}
            </button>
          </div>
        {/if}
      </div>
    {/if}
  </div>
{/if}

{#if warning}
  {@const activeWarning = warning}
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div
    class="warn-backdrop"
    onpointerdown={(e) => {
      warningBackdropDown = e.target === e.currentTarget;
    }}
    onclick={(e) => {
      if (warningBackdropDown && e.target === e.currentTarget && !warningBusy) {
        warning = null;
      }
      warningBackdropDown = false;
    }}
  >
    <div
      class="warn-modal"
      role="alertdialog"
      aria-modal="true"
      aria-label="Uncommitted changes warning"
      tabindex="-1"
    >
      {#if warning.kind === 'branch'}
        <header class="warn-head">
          <span class="warn-title">UNCOMMITTED CHANGES</span>
        </header>
        <p class="warn-desc">
          Switching to <code>{warning.targetBranch}</code> could overwrite or carry
          <strong>{warning.dirtyFiles.length}</strong> uncommitted file{warning.dirtyFiles.length === 1 ? '' : 's'}:
        </p>
        <ul class="dirty-list">
          {#each warning.dirtyFiles.slice(0, 10) as f (f.path)}
            {@const m = fileStatusMeta(f.status)}
            <li>
              <span class="dirty-st" style="color: {m.color}">{m.short}</span>
              <span class="dirty-path">{f.path}</span>
            </li>
          {/each}
          {#if warning.dirtyFiles.length > 10}
            <li class="dirty-more">+{warning.dirtyFiles.length - 10} more file(s)</li>
          {/if}
        </ul>
        <div class="warn-actions">
          <button type="button" class="wbtn primary" disabled={warningBusy} onclick={() => void confirmStashAndSwitch()}>
            {warningBusy ? 'WORKING...' : 'STASH & SWITCH'}
          </button>
          <button type="button" class="wbtn accent" disabled={warningBusy} onclick={() => void confirmCreateWorktreeInstead()}>
            NEW WORKTREE
          </button>
          <button type="button" class="wbtn danger" disabled={warningBusy} onclick={() => void confirmForceSwitch()}>
            DISCARD & SWITCH
          </button>
          <button type="button" class="wbtn ghost" disabled={warningBusy} onclick={() => (warning = null)}>
            CANCEL
          </button>
        </div>
      {:else if warning.kind === 'existing-wt'}
        <header class="warn-head">
          <span class="warn-title">BRANCH ALREADY IN WORKTREE</span>
        </header>
        <p class="warn-desc">
          Branch <code>{warning.targetBranch}</code> is already checked out at <code>{warning.existingPath}</code>.
          Switch this context directly to that worktree?
        </p>
        <div class="warn-actions">
          <button type="button" class="wbtn primary" onclick={confirmJumpToExistingWorktree}>
            SWITCH TO WORKTREE
          </button>
          <button type="button" class="wbtn ghost" onclick={() => (warning = null)}>
            CANCEL
          </button>
        </div>
      {:else if activeWarning.kind === 'worktree'}
        <header class="warn-head">
          <span class="warn-title">UNCOMMITTED FILES IN WORKTREE</span>
        </header>
        <p class="warn-desc">
          The current directory has <strong>{activeWarning.currentChangedCount}</strong> uncommitted file{activeWarning.currentChangedCount === 1 ? '' : 's'}.
          Switching this thread to <code>{activeWarning.targetWorktree.branch || activeWarning.targetWorktree.name}</code> leaves those files untouched on disk and hands off the next turn cleanly into the new worktree.
        </p>
        <div class="warn-actions">
          <button
            type="button"
            class="wbtn primary"
            onclick={() => applyWorktreeSelection(activeWarning.targetWorktree)}
          >
            SWITCH WORKTREE
          </button>
          <button type="button" class="wbtn ghost" onclick={() => (warning = null)}>
            CANCEL
          </button>
        </div>
      {/if}
    </div>
  </div>
{/if}

<style>
  .git-selector {
    position: relative;
    display: inline-flex;
    align-items: center;
    z-index: 25;
  }

  .git-selector:not(.open-state) {
    pointer-events: none;
  }

  /* Borderless carved-metal trigger across chat composer, Home, and GitView. */
  .branch-trigger {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    max-width: 240px;
    padding: 2px 3px;
    border-radius: 0;
    border: none;
    background: transparent;
    box-shadow: none;
    color: #71717a;
    font-size: 11.5px;
    font-weight: 500;
    letter-spacing: 0.02em;
    text-shadow:
      0 -1px 0 rgba(0, 0, 0, 0.9),
      0 0.75px 0 rgba(255, 255, 255, 0.1);
    cursor: pointer;
    transition: color 150ms ease, text-shadow 150ms ease, opacity 150ms ease;
  }

  .git-selector.compact .branch-trigger {
    padding: 2px 3px;
    font-size: 11.5px;
  }

  /* Match ProjectSelector's backgroundless carved-metal etched trigger and focus reveal on Home. */
  .git-selector.etched .branch-trigger {
    padding: 2px 4px;
    color: #a1a1aa;
    font-size: 13px;
    font-weight: 500;
    letter-spacing: 0.01em;
    text-shadow:
      0 -1px 0 rgba(0, 0, 0, 0.95),
      0 0.75px 0 rgba(255, 255, 255, 0.13);
    opacity: 0;
    clip-path: inset(-12px -12px -12px 100%);
    transition:
      clip-path 240ms cubic-bezier(0.22, 1, 0.36, 1),
      opacity 180ms ease,
      color 160ms ease,
      text-shadow 160ms ease;
  }

  .git-selector.etched.open-state .branch-trigger {
    opacity: 1;
    clip-path: inset(-12px -12px -12px -12px);
  }

  .branch-icon,
  .trigger-chev {
    flex: 0 0 auto;
    color: #52525b;
    filter: drop-shadow(0 -1px 0 rgba(0, 0, 0, 0.9))
      drop-shadow(0 0.75px 0 rgba(255, 255, 255, 0.1));
    transition: color 150ms ease, filter 150ms ease, transform 140ms ease;
  }

  .git-selector.etched .branch-icon,
  .git-selector.etched .trigger-chev {
    color: #71717a;
    filter: drop-shadow(0 -1px 0 rgba(0, 0, 0, 0.95))
      drop-shadow(0 0.75px 0 rgba(255, 255, 255, 0.13));
  }

  .branch-trigger:is(:hover, :focus-visible, .active):not(:disabled) {
    outline: none;
    color: #e4e4e7;
    text-shadow:
      0 0 3px rgba(228, 228, 231, 0.32),
      0 0 7px rgba(161, 161, 170, 0.16);
  }

  .branch-trigger:is(:hover, :focus-visible, .active):not(:disabled) .branch-icon,
  .branch-trigger:is(:hover, :focus-visible, .active):not(:disabled) .trigger-chev {
    color: #e4e4e7;
    filter: drop-shadow(0 0 3px rgba(228, 228, 231, 0.32))
      drop-shadow(0 0 6px rgba(161, 161, 170, 0.16));
  }

  .branch-trigger:disabled {
    opacity: 0.4;
    cursor: default;
  }

  .branch-icon {
    width: 12px;
    height: 12px;
  }

  .git-selector.etched .branch-icon {
    width: 13px;
    height: 13px;
  }

  .branch-name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-family: inherit;
  }

  .trigger-chev {
    width: 10px;
    height: 10px;
  }

  .trigger-chev.flipped {
    transform: rotate(180deg);
  }

  .git-popover {
    position: absolute;
    top: calc(100% + 8px);
    left: 0;
    width: 268px;
    max-height: 380px;
    display: flex;
    flex-direction: column;
    background: #141417;
    border: 1px solid #27272a;
    border-radius: 10px;
    box-shadow:
      0 18px 40px rgba(0, 0, 0, 0.72),
      inset 0 1px 0 rgba(255, 255, 255, 0.06);
    overflow: hidden;
    outline: none;
    z-index: 60;
    animation: pop-in-down 150ms cubic-bezier(0.22, 1, 0.36, 1) forwards;
  }

  .git-popover.align-right {
    left: auto;
    right: 0;
  }

  .git-popover.drop-up {
    top: auto;
    bottom: calc(100% + 8px);
    animation-name: pop-in-up;
  }

  @keyframes pop-in-down {
    from {
      opacity: 0;
      transform: translateY(-3px);
    }
    to {
      opacity: 1;
      transform: translateY(0);
    }
  }

  @keyframes pop-in-up {
    from {
      opacity: 0;
      transform: translateY(3px);
    }
    to {
      opacity: 1;
      transform: translateY(0);
    }
  }

  .pop-alert {
    padding: 6px 10px;
    font-size: 11px;
  }

  .pop-alert.err {
    background: rgba(239, 68, 68, 0.12);
    color: #fca5a5;
  }

  .pop-alert.ok {
    background: rgba(34, 197, 94, 0.12);
    color: #86efac;
  }

  .pop-section {
    padding: 9px 10px 8px;
    display: flex;
    flex-direction: column;
    gap: 6px;
    min-height: 0;
  }

  .sec-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 0 2px;
  }

  /* Laser-etched WORKTREES header into the dark metal surface. */
  .sec-label,
  .etched-kicker {
    font-size: 9.5px;
    font-weight: 700;
    letter-spacing: 0.14em;
    color: #46464f;
    text-shadow:
      0 -1px 0 rgba(0, 0, 0, 0.95),
      0 0.75px 0 rgba(255, 255, 255, 0.14);
    user-select: none;
  }

  .etched-kicker {
    font-size: 9px;
    flex: 0 0 auto;
  }

  /* LED-lit plus button matching Cardivore's groove + dotted LED icon aesthetic. */
  .led-plus-btn {
    width: 20px;
    height: 20px;
    padding: 0;
    border: none;
    background: transparent;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    cursor: pointer;
    flex: 0 0 auto;
    transition: opacity 140ms ease;
  }

  .led-plus-btn svg {
    width: 12px;
    height: 12px;
    overflow: visible;
    transition: transform 180ms cubic-bezier(0.22, 1, 0.36, 1);
  }

  .led-plus-btn.open svg {
    transform: rotate(45deg);
  }

  .led-plus-btn .groove {
    stroke: #71717a;
    stroke-width: 1.4;
    stroke-linecap: round;
    opacity: 0.45;
    filter: drop-shadow(0 -1px 0 rgba(0, 0, 0, 0.95))
      drop-shadow(0 0.75px 0 rgba(255, 255, 255, 0.16));
    transition: stroke 160ms ease, opacity 160ms ease, filter 160ms ease;
  }

  /* Open plus arm L = 8 -> 5 symmetric dots at 0..7.96; a dot exactly at L = 8 gets dropped by the renderer. */
  .led-plus-btn .leds-plus {
    stroke: #e4e4e7;
    stroke-width: 1.5;
    stroke-linecap: round;
    stroke-dasharray: 0.01 1.98;
    opacity: 0.85;
    filter: drop-shadow(0 0 2px rgba(244, 244, 245, 0.75))
      drop-shadow(0 0 6px rgba(212, 212, 216, 0.45));
    transition: opacity 160ms ease, stroke 160ms ease, filter 160ms ease;
  }

  .led-plus-btn:is(:hover, :focus-visible, .open) {
    outline: none;
  }

  .led-plus-btn:is(:hover, :focus-visible, .open):not(:disabled) .leds-plus {
    opacity: 1;
    stroke: #ffffff;
    filter: drop-shadow(0 0 2.5px rgba(244, 244, 245, 0.98))
      drop-shadow(0 0 8px rgba(212, 212, 216, 0.72));
  }

  .branch-create-btn {
    width: 18px;
    height: 18px;
  }

  .branch-create-btn svg {
    width: 11px;
    height: 11px;
  }

  .branch-create-btn:disabled {
    cursor: default;
  }

  .branch-create-btn:disabled .groove {
    stroke: #52525b;
    opacity: 0.55;
  }

  .branch-create-btn:disabled .leds-plus {
    opacity: 0;
  }

  .branch-create-btn.ready .leds-plus {
    opacity: 0.92;
  }

  /* Borderless, etched worktree creation flow. */
  .wt-form {
    padding: 2px 2px 6px;
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .wt-mode-row {
    display: flex;
    align-items: center;
    gap: 14px;
  }

  .mode-tab {
    padding: 0;
    border: none;
    background: transparent;
    font-size: 11px;
    font-weight: 500;
    letter-spacing: 0.01em;
    color: #52525b;
    text-shadow:
      0 -1px 0 rgba(0, 0, 0, 0.95),
      0 0.75px 0 rgba(255, 255, 255, 0.13);
    cursor: pointer;
    transition: color 150ms ease, text-shadow 150ms ease;
  }

  .mode-tab:hover {
    color: #a1a1aa;
  }

  .mode-tab.active {
    color: #e4e4e7;
    text-shadow:
      0 0 3px rgba(228, 228, 231, 0.32),
      0 0 7px rgba(161, 161, 170, 0.16);
  }

  .mode-tab:focus-visible {
    outline: none;
  }

  .flat-input {
    width: 100%;
    height: 22px;
    padding: 0;
    border: none;
    background: transparent;
    color: #e4e4e7;
    caret-color: #e4e4e7;
    font-size: 11.5px;
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    outline: none;
  }

  .flat-input::placeholder {
    color: #4a4a54;
    font-family: inherit;
  }

  .compact-input {
    font-size: 11px;
    height: 20px;
  }

  .wt-create-foot,
  .wt-existing-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }

  .wt-base-slot {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
    flex: 1 1 auto;
  }

  .inline-branch-btn {
    min-width: 0;
    padding: 0;
    border: none;
    background: transparent;
    color: #a1a1aa;
    display: inline-flex;
    align-items: center;
    gap: 4px;
    cursor: pointer;
    transition: color 140ms ease, text-shadow 140ms ease;
  }

  .inline-branch-btn:is(:hover, :focus-visible, .open):not(:disabled) {
    outline: none;
    color: #e4e4e7;
    text-shadow:
      0 0 3px rgba(228, 228, 231, 0.28),
      0 0 6px rgba(161, 161, 170, 0.14);
  }

  .create-text-btn {
    flex: 0 0 auto;
    padding: 0;
    border: none;
    background: transparent;
    font-size: 9.5px;
    font-weight: 700;
    letter-spacing: 0.14em;
    color: #e4e4e7;
    text-shadow:
      0 0 3px rgba(244, 244, 245, 0.45),
      0 0 7px rgba(212, 212, 216, 0.22);
    cursor: pointer;
    transition: color 150ms ease, text-shadow 150ms ease, opacity 150ms ease;
  }

  .create-text-btn:is(:hover, :focus-visible):not(:disabled) {
    outline: none;
    color: #ffffff;
    text-shadow:
      0 0 4px rgba(244, 244, 245, 0.85),
      0 0 10px rgba(212, 212, 216, 0.42);
  }

  .create-text-btn:disabled {
    color: #46464f;
    text-shadow:
      0 -1px 0 rgba(0, 0, 0, 0.95),
      0 0.75px 0 rgba(255, 255, 255, 0.12);
    cursor: default;
  }

  .inline-picker {
    padding: 2px 0 0 8px;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }

  .wt-list {
    display: flex;
    flex-direction: column;
    gap: 2px;
    max-height: 280px;
    overflow-y: auto;
  }

  .wt-list::-webkit-scrollbar,
  .branch-list::-webkit-scrollbar {
    width: 4px;
  }

  .wt-list::-webkit-scrollbar-track,
  .branch-list::-webkit-scrollbar-track {
    background: transparent;
  }

  .wt-list::-webkit-scrollbar-thumb,
  .branch-list::-webkit-scrollbar-thumb {
    background: #27272a;
    border-radius: 3px;
  }

  .wt-group {
    display: flex;
    flex-direction: column;
  }

  /* Sleek, borderless single-line worktree row. */
  .wt-row {
    display: flex;
    align-items: center;
    gap: 6px;
    height: 25px;
    padding: 0 2px;
  }

  .wt-select {
    flex: 1 1 auto;
    min-width: 0;
    height: 100%;
    padding: 0;
    border: none;
    background: transparent;
    color: #71717a;
    display: flex;
    align-items: center;
    text-align: left;
    cursor: pointer;
    transition: color 140ms ease, text-shadow 140ms ease;
  }

  .wt-row.active .wt-select {
    color: #d4d4d8;
  }

  .wt-select:is(:hover, :focus-visible):not(:disabled) {
    outline: none;
    color: #f4f4f5;
    text-shadow:
      0 0 3px rgba(228, 228, 231, 0.28),
      0 0 6px rgba(161, 161, 170, 0.14);
  }

  .wt-label {
    font-size: 11px;
    font-weight: 500;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .wt-label.is-main {
    font-size: 9.5px;
    font-weight: 600;
    letter-spacing: 0.12em;
  }

  /* Borderless inline branch trigger on each worktree row. */
  .wt-branch-btn {
    flex: 0 1 auto;
    max-width: 65%;
    height: 22px;
    padding: 0;
    border: none;
    background: transparent;
    color: #a1a1aa;
    display: inline-flex;
    align-items: center;
    gap: 4px;
    cursor: pointer;
    transition: color 140ms ease, text-shadow 140ms ease;
  }

  .wt-row.active .wt-branch-btn {
    color: #d4d4d8;
  }

  .wt-branch-btn:is(:hover, :focus-visible, .open):not(:disabled) {
    outline: none;
    color: #f4f4f5;
    text-shadow:
      0 0 3px rgba(228, 228, 231, 0.32),
      0 0 7px rgba(161, 161, 170, 0.16);
  }

  .mini-branch-icon {
    width: 11px;
    height: 11px;
    flex: 0 0 auto;
    color: #52525b;
    transition: color 140ms ease;
  }

  .wt-branch-btn:is(:hover, :focus-visible, .open):not(:disabled) .mini-branch-icon {
    color: #e4e4e7;
  }

  .wt-branch-name {
    font-size: 11px;
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .mini-chev {
    width: 9px;
    height: 9px;
    flex: 0 0 auto;
    color: #52525b;
    transition: transform 140ms ease, color 140ms ease;
  }

  .mini-chev.flipped {
    transform: rotate(180deg);
    color: #a1a1aa;
  }

  /* Borderless inline branch switcher directly beneath the selected worktree row. */
  .wt-branch-tray {
    margin: 2px 0 4px 8px;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 3px;
  }

  .branch-search-row {
    display: flex;
    align-items: center;
    gap: 4px;
    padding: 0 2px;
  }

  .branch-search {
    flex: 1 1 auto;
    min-width: 0;
    height: 22px;
    padding: 0;
    border: none;
    background: transparent;
    color: #e4e4e7;
    caret-color: #e4e4e7;
    font-size: 11px;
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    outline: none;
  }

  .branch-search::placeholder {
    color: #4a4a54;
    font-family: inherit;
  }

  .branch-list {
    display: flex;
    flex-direction: column;
    gap: 1px;
    max-height: 140px;
    overflow-y: auto;
  }

  /* Sleek, borderless single-line branch row. */
  .br-row {
    width: 100%;
    height: 22px;
    padding: 0 2px;
    border: none;
    background: transparent;
    color: #71717a;
    display: flex;
    align-items: center;
    gap: 6px;
    text-align: left;
    cursor: pointer;
    transition: color 130ms ease, text-shadow 130ms ease;
  }

  .br-row:is(:hover, :focus-visible):not(:disabled) {
    outline: none;
    color: #f4f4f5;
    text-shadow:
      0 0 3px rgba(228, 228, 231, 0.3),
      0 0 7px rgba(161, 161, 170, 0.16);
  }

  .br-row.active {
    color: #e4e4e7;
    text-shadow:
      0 0 3px rgba(228, 228, 231, 0.25),
      0 0 6px rgba(161, 161, 170, 0.12);
  }

  .br-name {
    flex: 1 1 auto;
    min-width: 0;
    font-size: 11px;
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .branch-sync {
    padding: 2px;
    font-size: 10px;
    color: #52525b;
    user-select: none;
  }

  .mini-tag {
    font-size: 8.5px;
    font-weight: 700;
    letter-spacing: 0.08em;
    flex: 0 0 auto;
  }

  .mini-tag.muted {
    color: #52525b;
  }

  .mini-tag.wt {
    color: #7dd3fc;
  }

  .pop-foot {
    display: flex;
    align-items: center;
    justify-content: flex-end;
    padding: 2px 10px 8px;
  }

  .foot-btn {
    padding: 2px 0;
    border: none;
    background: transparent;
    color: #71717a;
    font-size: 9.5px;
    font-weight: 700;
    letter-spacing: 0.12em;
    text-shadow:
      0 -1px 0 rgba(0, 0, 0, 0.95),
      0 0.75px 0 rgba(255, 255, 255, 0.13);
    cursor: pointer;
    transition: color 140ms ease, text-shadow 140ms ease;
  }

  .foot-btn:is(:hover, :focus-visible):not(:disabled) {
    outline: none;
    color: #e4e4e7;
    text-shadow:
      0 0 3px rgba(228, 228, 231, 0.35),
      0 0 7px rgba(161, 161, 170, 0.18);
  }

  /* Uncommitted changes warning modal */
  .warn-backdrop {
    position: fixed;
    inset: 0;
    background: rgba(0, 0, 0, 0.68);
    backdrop-filter: blur(4px);
    display: flex;
    align-items: center;
    justify-content: center;
    z-index: 200;
    padding: 20px;
  }

  .warn-modal {
    width: 100%;
    max-width: 470px;
    background: #141417;
    border: 1px solid #27272a;
    border-radius: 12px;
    box-shadow: 0 24px 56px rgba(0, 0, 0, 0.8);
    overflow: hidden;
    outline: none;
  }

  .warn-head {
    display: flex;
    align-items: center;
    padding: 14px 16px 0;
  }

  .warn-title {
    font-size: 10px;
    font-weight: 700;
    letter-spacing: 0.14em;
    color: #52525b;
    text-shadow:
      0 -1px 0 rgba(0, 0, 0, 0.95),
      0 0.75px 0 rgba(255, 255, 255, 0.14);
    user-select: none;
  }

  .warn-desc {
    margin: 10px 16px 12px;
    font-size: 12.5px;
    line-height: 1.55;
    color: #a1a1aa;
  }

  .warn-desc code {
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    font-size: 11.5px;
    color: #e4e4e7;
  }

  .dirty-list {
    list-style: none;
    margin: 0 16px 14px;
    padding: 8px 10px;
    max-height: 170px;
    overflow-y: auto;
    background: #101013;
    border-radius: 7px;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }

  .dirty-list li {
    display: flex;
    align-items: center;
    gap: 8px;
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    font-size: 11px;
  }

  .dirty-st {
    width: 12px;
    text-align: center;
    font-size: 10px;
    font-weight: 700;
    flex: 0 0 auto;
  }

  .dirty-path {
    color: #d4d4d8;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .dirty-more {
    color: #71717a;
    padding-left: 20px;
  }

  .warn-actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 14px;
    padding: 8px 16px 15px;
  }

  .wbtn {
    padding: 2px 0;
    border: none;
    background: transparent;
    font-size: 10px;
    font-weight: 700;
    letter-spacing: 0.12em;
    cursor: pointer;
    transition: color 140ms ease, text-shadow 140ms ease, opacity 140ms ease;
  }

  .wbtn:focus-visible {
    outline: none;
  }

  .wbtn.primary {
    color: #e4e4e7;
    text-shadow:
      0 0 3px rgba(244, 244, 245, 0.35),
      0 0 7px rgba(212, 212, 216, 0.18);
  }

  .wbtn.primary:hover:not(:disabled) {
    color: #ffffff;
    text-shadow:
      0 0 4px rgba(244, 244, 245, 0.85),
      0 0 10px rgba(212, 212, 216, 0.4);
  }

  .wbtn.accent {
    color: #a1a1aa;
  }

  .wbtn.accent:hover:not(:disabled) {
    color: #e4e4e7;
    text-shadow:
      0 0 3px rgba(228, 228, 231, 0.35),
      0 0 7px rgba(161, 161, 170, 0.18);
  }

  .wbtn.danger {
    color: #f87171;
    opacity: 0.8;
  }

  .wbtn.danger:hover:not(:disabled) {
    opacity: 1;
    color: #fca5a5;
    text-shadow: 0 0 6px rgba(248, 113, 113, 0.55);
  }

  .wbtn.ghost {
    color: #52525b;
    text-shadow:
      0 -1px 0 rgba(0, 0, 0, 0.95),
      0 0.75px 0 rgba(255, 255, 255, 0.13);
    margin-left: auto;
  }

  .wbtn.ghost:hover:not(:disabled) {
    color: #a1a1aa;
    text-shadow: none;
  }

  .wbtn:disabled {
    opacity: 0.4;
    cursor: default;
  }
</style>
