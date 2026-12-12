<script lang="ts">
  import { untrack } from 'svelte';
  import {
    GetProjectPageRevision,
    ListProjectPageRevisions,
    RestoreProjectPageRevision,
  } from '../bindings/cardivore/internal/store/store.js';
  import type {
    ProjectPage,
    ProjectPageRevision,
    ProjectPageRevisionSummary,
  } from '../bindings/cardivore/internal/store/models.js';
  import { computeUnifiedDiff, type DiffRow } from './docDiff.js';

  let {
    open = false,
    projectId,
    projectName,
    activePageId = '',
    activePageTitle = '',
    revisionSignal = 0,
    onRestored,
    onClose,
  }: {
    open?: boolean;
    projectId: string;
    projectName: string;
    activePageId?: string;
    activePageTitle?: string;
    revisionSignal?: number;
    onRestored: (page: ProjectPage) => void;
    onClose: () => void;
  } = $props();

  type HistoryScope = 'page' | 'project';
  type DiffMode = 'hunks' | 'full';

  let scope = $state<HistoryScope>('page');
  let diffMode = $state<DiffMode>('hunks');
  let revisions = $state<ProjectPageRevisionSummary[]>([]);
  let selectedId = $state<string>('');
  let selectedDetail = $state<ProjectPageRevision | null>(null);
  let loadingList = $state(false);
  let loadingDetail = $state(false);
  let restoring = $state(false);
  let confirmRestoreId = $state<string>('');
  let errorMsg = $state('');

  let listSeq = 0;
  let detailSeq = 0;

  const diff = $derived.by(() => {
    if (!selectedDetail) return null;
    return computeUnifiedDiff(selectedDetail.beforeContent, selectedDetail.afterContent, 3);
  });

  const titleChanged = $derived(
    Boolean(
      selectedDetail &&
        selectedDetail.beforeTitle &&
        selectedDetail.afterTitle &&
        selectedDetail.beforeTitle !== selectedDetail.afterTitle,
    ),
  );

  const loadDetail = async (revId: string): Promise<void> => {
    const seq = ++detailSeq;
    if (!revId) {
      selectedDetail = null;
      return;
    }
    loadingDetail = true;
    errorMsg = '';
    try {
      const full = await GetProjectPageRevision(revId);
      if (seq !== detailSeq) return;
      selectedDetail = full;
    } catch (err) {
      if (seq !== detailSeq) return;
      errorMsg = String(err);
      selectedDetail = null;
    } finally {
      if (seq === detailSeq) {
        loadingDetail = false;
      }
    }
  };

  const loadRevisions = async (targetScope: HistoryScope): Promise<void> => {
    if (!projectId) return;
    const seq = ++listSeq;
    loadingList = true;
    errorMsg = '';
    try {
      const filterPageId = targetScope === 'page' ? activePageId : '';
      const list = (await ListProjectPageRevisions(projectId, filterPageId, 150)) ?? [];
      if (seq !== listSeq) return;
      revisions = list;
      const keep = list.find((r) => r.id === selectedId);
      const nextId = keep?.id ?? list[0]?.id ?? '';
      selectedId = nextId;
      confirmRestoreId = '';
      void loadDetail(nextId);
    } catch (err) {
      if (seq !== listSeq) return;
      errorMsg = String(err);
      revisions = [];
      selectedId = '';
      selectedDetail = null;
    } finally {
      if (seq === listSeq) {
        loadingList = false;
      }
    }
  };

  $effect(() => {
    const isOpen = open;
    const pid = projectId;
    const curScope = scope;
    const pageId = activePageId;
    const sig = revisionSignal;
    void pid;
    void pageId;
    void sig;
    if (!isOpen) return;
    untrack(() => {
      void loadRevisions(curScope);
    });
  });

  const selectRevision = (id: string): void => {
    if (id === selectedId) return;
    selectedId = id;
    confirmRestoreId = '';
    void loadDetail(id);
  };

  const handleRestore = async (): Promise<void> => {
    if (!selectedDetail || restoring) return;
    if (confirmRestoreId !== selectedDetail.id) {
      confirmRestoreId = selectedDetail.id;
      return;
    }
    restoring = true;
    errorMsg = '';
    try {
      const restoredPage = await RestoreProjectPageRevision(selectedDetail.id);
      confirmRestoreId = '';
      onRestored(restoredPage);
      await loadRevisions(scope);
    } catch (err) {
      errorMsg = String(err);
    } finally {
      restoring = false;
    }
  };

  const handleKeydown = (e: KeyboardEvent): void => {
    if (!open) return;
    if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      if (confirmRestoreId) {
        confirmRestoreId = '';
      } else {
        onClose();
      }
      return;
    }
    if (revisions.length === 0) return;
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      const idx = revisions.findIndex((r) => r.id === selectedId);
      if (idx < 0) return;
      const nextIdx =
        e.key === 'ArrowDown'
          ? Math.min(revisions.length - 1, idx + 1)
          : Math.max(0, idx - 1);
      if (nextIdx !== idx) {
        e.preventDefault();
        e.stopPropagation();
        selectRevision(revisions[nextIdx].id);
      }
    }
  };

  const actionLabel = (action: string): string => {
    switch (action) {
      case 'created':
        return 'CREATED';
      case 'deleted':
        return 'DELETED';
      case 'restored':
        return 'RESTORED';
      default:
        return 'EDITED';
    }
  };

  const formatRelativeTime = (iso: string): string => {
    const ts = Date.parse(iso);
    if (!Number.isFinite(ts)) return '';
    const diffSec = Math.max(0, Math.floor((Date.now() - ts) / 1000));
    if (diffSec < 60) return 'just now';
    const diffMin = Math.floor(diffSec / 60);
    if (diffMin < 60) return `${diffMin}m ago`;
    const diffHr = Math.floor(diffMin / 60);
    if (diffHr < 24) return `${diffHr}h ago`;
    const d = new Date(ts);
    return d.toLocaleDateString(undefined, { month: 'short', day: 'numeric' });
  };

  const formatExactTime = (iso: string): string => {
    const ts = Date.parse(iso);
    if (!Number.isFinite(ts)) return '';
    return new Date(ts).toLocaleString(undefined, {
      month: 'short',
      day: 'numeric',
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
    });
  };
</script>

<svelte:window onkeydown={handleKeydown} />

{#snippet diffTableRows(rows: DiffRow[])}
  {#each rows as row, rowIdx (rowIdx)}
    <div
      class="diff-row"
      class:row-add={row.kind === 'add'}
      class:row-remove={row.kind === 'remove'}
    >
      <span class="ln ln-old">{row.oldLine ?? ''}</span>
      <span class="ln ln-new">{row.newLine ?? ''}</span>
      <span class="gutter" aria-hidden="true">
        {row.kind === 'add' ? '+' : row.kind === 'remove' ? '-' : ' '}
      </span>
      <span class="code-line">
        {#if row.segments && row.segments.length > 0}
          {#each row.segments as seg, sIdx (sIdx)}
            {#if seg.changed}
              <mark class={row.kind === 'add' ? 'seg-add' : 'seg-rem'}>{seg.text}</mark>
            {:else}
              {seg.text}
            {/if}
          {/each}
        {:else}
          {row.text || ' '}
        {/if}
      </span>
    </div>
  {/each}
{/snippet}

{#if open}
  <div
    class="history-backdrop"
    role="presentation"
    onclick={(e) => {
      if (e.target === e.currentTarget) onClose();
    }}
  >
    <div class="history-modal" role="dialog" aria-modal="true" aria-label="Documentation edit history">
      <header class="modal-head">
        <div class="head-left">
          <svg class="head-icon" viewBox="0 0 16 16" fill="none" aria-hidden="true">
            <circle cx="4.25" cy="3.5" r="1.75" stroke="currentColor" stroke-width="1.35" />
            <circle cx="4.25" cy="12.5" r="1.75" stroke="currentColor" stroke-width="1.35" />
            <circle cx="11.75" cy="6.5" r="1.75" stroke="currentColor" stroke-width="1.35" />
            <path d="M4.25 5.25v5.5M11.75 8.25c0 2.2-2.2 2.75-7.5 2.75" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" />
          </svg>
          <span class="head-title">DOC HISTORY</span>
          <span class="head-sep" aria-hidden="true">//</span>
          <span class="head-sub">{scope === 'page' && activePageTitle ? activePageTitle : projectName}</span>
          <span class="head-count">[ {revisions.length} ]</span>
        </div>

        <div class="head-right">
          <div class="scope-switch" role="tablist" aria-label="History scope">
            <button
              type="button"
              role="tab"
              class="scope-btn"
              class:active={scope === 'page'}
              aria-selected={scope === 'page'}
              disabled={!activePageId}
              onclick={() => (scope = 'page')}
            >
              THIS PAGE
            </button>
            <button
              type="button"
              role="tab"
              class="scope-btn"
              class:active={scope === 'project'}
              aria-selected={scope === 'project'}
              onclick={() => (scope = 'project')}
            >
              ALL DOCS
            </button>
          </div>

          <button type="button" class="close-btn" aria-label="Close history" onclick={onClose}>
            <svg viewBox="0 0 12 12" fill="none" aria-hidden="true">
              <line x1="2.5" y1="2.5" x2="9.5" y2="9.5" stroke="currentColor" stroke-width="1.45" stroke-linecap="round" />
              <line x1="9.5" y1="2.5" x2="2.5" y2="9.5" stroke="currentColor" stroke-width="1.45" stroke-linecap="round" />
            </svg>
          </button>
        </div>
      </header>

      <div class="modal-body">
        <aside class="commit-list" aria-label="Revision log">
          {#if loadingList && revisions.length === 0}
            <div class="empty-pane">Loading history…</div>
          {:else if revisions.length === 0}
            <div class="empty-pane">
              <span class="empty-kicker">NO REVISIONS YET</span>
              <p class="empty-copy">
                Future edits by you or an AI agent will be tracked here with git-style diffs.
              </p>
            </div>
          {:else}
            {#each revisions as rev (rev.id)}
              <button
                type="button"
                class="commit-row"
                class:selected={rev.id === selectedId}
                class:act-created={rev.action === 'created'}
                class:act-updated={rev.action === 'updated'}
                class:act-deleted={rev.action === 'deleted'}
                class:act-restored={rev.action === 'restored'}
                onclick={() => selectRevision(rev.id)}
              >
                <div class="commit-top">
                  <span class="commit-dot" aria-hidden="true"></span>
                  <span class="commit-action">{actionLabel(rev.action)}</span>
                  <span class="author-pill" class:agent={rev.author === 'agent'}>
                    {rev.author === 'agent' ? 'AGENT' : 'YOU'}
                  </span>
                  <span class="commit-time">{formatRelativeTime(rev.createdAt)}</span>
                </div>

                {#if scope === 'project' || (rev.beforeTitle && rev.afterTitle && rev.beforeTitle !== rev.afterTitle)}
                  <div class="commit-page">{rev.pageTitle || rev.beforeTitle || 'Untitled'}</div>
                {/if}

                <div class="commit-stats">
                  {#if rev.linesAdded > 0}
                    <span class="stat-add">+{rev.linesAdded}</span>
                  {/if}
                  {#if rev.linesRemoved > 0}
                    <span class="stat-rem">-{rev.linesRemoved}</span>
                  {/if}
                  {#if rev.linesAdded === 0 && rev.linesRemoved === 0}
                    <span class="stat-meta">
                      {rev.beforeTitle !== rev.afterTitle ? 'Title renamed' : 'Metadata change'}
                    </span>
                  {/if}
                </div>
              </button>
            {/each}
          {/if}
        </aside>

        <section class="diff-pane" aria-label="Revision diff">
          {#if errorMsg}
            <div class="diff-error">{errorMsg}</div>
          {:else if loadingDetail && !selectedDetail}
            <div class="empty-pane">Loading diff…</div>
          {:else if !selectedDetail}
            <div class="empty-pane">
              <span class="empty-kicker">SELECT A REVISION</span>
              <p class="empty-copy">Choose an entry on the left to inspect added and removed lines.</p>
            </div>
          {:else}
            <header class="diff-head">
              <div class="diff-head-info">
                <div class="diff-title-row">
                  <span class="diff-page-title">
                    {selectedDetail.afterTitle || selectedDetail.beforeTitle || selectedDetail.pageTitle}
                  </span>
                  <span class="author-pill" class:agent={selectedDetail.author === 'agent'}>
                    {selectedDetail.author === 'agent' ? 'AGENT' : 'YOU'}
                  </span>
                  <span class="diff-action-tag act-{selectedDetail.action}">
                    {actionLabel(selectedDetail.action)}
                  </span>
                </div>
                <div class="diff-sub-row">
                  <span class="diff-timestamp">{formatExactTime(selectedDetail.createdAt)}</span>
                  <span class="diff-totals">
                    <span class="stat-add">+{selectedDetail.linesAdded}</span>
                    <span class="stat-rem">-{selectedDetail.linesRemoved}</span>
                  </span>
                </div>
              </div>

              <div class="diff-head-actions">
                <div class="mode-switch" role="group" aria-label="Diff view mode">
                  <button
                    type="button"
                    class="mode-btn"
                    class:active={diffMode === 'hunks'}
                    onclick={() => (diffMode = 'hunks')}
                  >
                    HUNKS
                  </button>
                  <button
                    type="button"
                    class="mode-btn"
                    class:active={diffMode === 'full'}
                    onclick={() => (diffMode = 'full')}
                  >
                    FULL
                  </button>
                </div>

                {#if confirmRestoreId === selectedDetail.id}
                  <button
                    type="button"
                    class="restore-btn confirm"
                    disabled={restoring}
                    onclick={() => void handleRestore()}
                  >
                    {restoring ? 'RESTORING…' : 'CONFIRM'}
                  </button>
                  <button
                    type="button"
                    class="restore-btn cancel"
                    disabled={restoring}
                    onclick={() => (confirmRestoreId = '')}
                  >
                    CANCEL
                  </button>
                {:else}
                  <button
                    type="button"
                    class="restore-btn"
                    disabled={restoring}
                    title={selectedDetail.action === 'deleted' ? 'Recreate this deleted page' : 'Restore page to this revision'}
                    onclick={() => void handleRestore()}
                  >
                    {selectedDetail.action === 'deleted' ? 'UNDELETE' : 'RESTORE'}
                  </button>
                {/if}
              </div>
            </header>

            {#if titleChanged}
              <div class="rename-banner">
                <span class="rename-label">RENAMED</span>
                <span class="rename-old">{selectedDetail.beforeTitle}</span>
                <span class="rename-arrow" aria-hidden="true">→</span>
                <span class="rename-new">{selectedDetail.afterTitle}</span>
              </div>
            {/if}

            <div class="diff-scroll">
              {#if diff && diffMode === 'hunks'}
                {#if diff.hunks.length === 0}
                  <div class="no-content-diff">No markdown body changes in this revision.</div>
                {:else}
                  {#each diff.hunks as hunk, hIdx (hIdx)}
                    <div class="hunk-header">{hunk.header}</div>
                    {@render diffTableRows(hunk.lines)}
                  {/each}
                {/if}
              {:else if diff}
                {#if diff.allRows.length === 0}
                  <div class="no-content-diff">Empty document.</div>
                {:else}
                  {@render diffTableRows(diff.allRows)}
                {/if}
              {/if}
            </div>
          {/if}
        </section>
      </div>
    </div>
  </div>
{/if}

<style>
  .history-backdrop {
    position: fixed;
    top: 36px;
    left: 0;
    right: 0;
    bottom: 0;
    z-index: 30;
    background: rgba(9, 9, 11, 0.7);
    backdrop-filter: blur(4px);
    display: flex;
    align-items: stretch;
    justify-content: center;
    padding: 16px;
  }

  .history-modal {
    width: min(1140px, 100%);
    height: 100%;
    border-radius: 14px;
    background: var(--bg);
    border: 1px solid rgba(255, 255, 255, 0.09);
    box-shadow:
      0 26px 64px rgba(0, 0, 0, 0.78),
      inset 0 1px 0 rgba(255, 255, 255, 0.06);
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }

  .modal-head {
    flex: 0 0 auto;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 12px 16px;
    border-bottom: 1px solid rgba(255, 255, 255, 0.07);
    user-select: none;
  }

  .head-left {
    min-width: 0;
    display: flex;
    align-items: center;
    gap: 8px;
  }

  .head-icon {
    width: 14px;
    height: 14px;
    color: #a1a1aa;
    flex: 0 0 auto;
  }

  .head-title {
    font-size: 10.5px;
    font-weight: 600;
    letter-spacing: 0.16em;
    color: #e4e4e7;
    flex: 0 0 auto;
  }

  .head-sep {
    font-size: 10px;
    color: #3f3f46;
  }

  .head-sub {
    font-size: 12px;
    color: #a1a1aa;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .head-count {
    font-size: 10px;
    color: #52525b;
    flex: 0 0 auto;
  }

  .head-right {
    display: flex;
    align-items: center;
    gap: 10px;
    flex: 0 0 auto;
  }

  .scope-switch,
  .mode-switch {
    display: inline-flex;
    padding: 2px;
    border-radius: 8px;
    background: #121215;
    border: 1px solid rgba(255, 255, 255, 0.07);
    box-shadow: inset 0 1px 3px rgba(0, 0, 0, 0.6);
  }

  .scope-btn,
  .mode-btn {
    padding: 4px 10px;
    border-radius: 6px;
    border: none;
    background: transparent;
    font: inherit;
    font-size: 9.5px;
    font-weight: 600;
    letter-spacing: 0.14em;
    color: #71717a;
    cursor: pointer;
    transition: background-color 140ms ease, color 140ms ease;
  }

  .scope-btn:hover:not(:disabled),
  .mode-btn:hover {
    color: #d4d4d8;
  }

  .scope-btn.active,
  .mode-btn.active {
    background: #222228;
    color: #f4f4f5;
    box-shadow: 0 1px 2px rgba(0, 0, 0, 0.5);
  }

  .scope-btn:disabled {
    opacity: 0.4;
    cursor: not-allowed;
  }

  .close-btn {
    width: 28px;
    height: 28px;
    padding: 0;
    border-radius: 8px;
    border: 1px solid rgba(255, 255, 255, 0.08);
    background: #16161a;
    color: #a1a1aa;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    cursor: pointer;
    transition: color 140ms ease, background-color 140ms ease, border-color 140ms ease;
  }

  .close-btn svg {
    width: 11px;
    height: 11px;
  }

  .close-btn:hover {
    color: #fafafa;
    background: #202026;
    border-color: rgba(255, 255, 255, 0.16);
  }

  .modal-body {
    flex: 1 1 auto;
    min-height: 0;
    display: flex;
  }

  .commit-list {
    width: 300px;
    flex: 0 0 300px;
    border-right: 1px solid rgba(255, 255, 255, 0.06);
    background: #121215;
    overflow-y: auto;
    padding: 10px;
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .commit-list::-webkit-scrollbar,
  .diff-scroll::-webkit-scrollbar {
    width: 6px;
    height: 6px;
  }

  .commit-list::-webkit-scrollbar-thumb,
  .diff-scroll::-webkit-scrollbar-thumb {
    background: #27272a;
    border-radius: 3px;
  }

  .commit-row {
    width: 100%;
    padding: 9px 10px;
    border-radius: 9px;
    border: 1px solid transparent;
    background: transparent;
    text-align: left;
    font: inherit;
    color: inherit;
    display: flex;
    flex-direction: column;
    gap: 5px;
    cursor: pointer;
    transition: background-color 140ms ease, border-color 140ms ease;
  }

  .commit-row:hover {
    background: rgba(255, 255, 255, 0.035);
    border-color: rgba(255, 255, 255, 0.06);
  }

  .commit-row.selected {
    background: #1b1b20;
    border-color: rgba(255, 255, 255, 0.13);
    box-shadow:
      inset 0 1px 0 rgba(255, 255, 255, 0.05),
      0 2px 8px rgba(0, 0, 0, 0.35);
  }

  .commit-top {
    display: flex;
    align-items: center;
    gap: 6px;
  }

  .commit-dot {
    width: 6px;
    height: 6px;
    border-radius: 50%;
    flex: 0 0 auto;
    background: #60a5fa;
  }

  .act-created .commit-dot {
    background: #4ade80;
    box-shadow: 0 0 6px rgba(74, 222, 128, 0.7);
  }

  .act-updated .commit-dot {
    background: #60a5fa;
    box-shadow: 0 0 6px rgba(96, 165, 250, 0.65);
  }

  .act-deleted .commit-dot {
    background: #f87171;
    box-shadow: 0 0 6px rgba(248, 113, 113, 0.7);
  }

  .act-restored .commit-dot {
    background: #c084fc;
    box-shadow: 0 0 6px rgba(192, 132, 252, 0.7);
  }

  .commit-action {
    font-size: 9.5px;
    font-weight: 600;
    letter-spacing: 0.13em;
    color: #d4d4d8;
  }

  .author-pill {
    padding: 1px 6px;
    border-radius: 999px;
    font-size: 8.5px;
    font-weight: 600;
    letter-spacing: 0.12em;
    color: #a1a1aa;
    background: rgba(255, 255, 255, 0.06);
    border: 1px solid rgba(255, 255, 255, 0.08);
  }

  .author-pill.agent {
    color: #fdba74;
    background: rgba(251, 146, 60, 0.12);
    border-color: rgba(251, 146, 60, 0.28);
  }

  .commit-time {
    margin-left: auto;
    font-size: 10px;
    color: #71717a;
    flex: 0 0 auto;
  }

  .commit-page {
    font-size: 12px;
    font-weight: 500;
    color: #e4e4e7;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .commit-stats {
    display: flex;
    align-items: center;
    gap: 7px;
    font-family: ui-monospace, 'Cascadia Code', 'JetBrains Mono', Consolas, monospace;
    font-size: 11px;
  }

  .stat-add {
    color: #4ade80;
    font-weight: 600;
  }

  .stat-rem {
    color: #f87171;
    font-weight: 600;
  }

  .stat-meta {
    font-family: inherit;
    font-size: 10.5px;
    color: #71717a;
  }

  .diff-pane {
    flex: 1 1 auto;
    min-width: 0;
    display: flex;
    flex-direction: column;
    background: #16161a;
  }

  .diff-head {
    flex: 0 0 auto;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 12px 16px;
    border-bottom: 1px solid rgba(255, 255, 255, 0.06);
    background: #141418;
  }

  .diff-head-info {
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }

  .diff-title-row {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
  }

  .diff-page-title {
    font-size: 14px;
    font-weight: 600;
    color: #f4f4f5;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .diff-action-tag {
    font-size: 9px;
    font-weight: 600;
    letter-spacing: 0.14em;
    color: #93c5fd;
  }

  .diff-action-tag.act-created {
    color: #86efac;
  }

  .diff-action-tag.act-deleted {
    color: #fca5a5;
  }

  .diff-action-tag.act-restored {
    color: #d8b4fe;
  }

  .diff-sub-row {
    display: flex;
    align-items: center;
    gap: 12px;
    font-size: 11px;
    color: #71717a;
  }

  .diff-totals {
    display: inline-flex;
    gap: 7px;
    font-family: ui-monospace, 'Cascadia Code', 'JetBrains Mono', Consolas, monospace;
    font-size: 11px;
  }

  .diff-head-actions {
    display: flex;
    align-items: center;
    gap: 8px;
    flex: 0 0 auto;
  }

  .restore-btn {
    padding: 6px 11px;
    border-radius: 7px;
    border: 1px solid rgba(255, 255, 255, 0.11);
    background: #1e1e24;
    font: inherit;
    font-size: 9.5px;
    font-weight: 600;
    letter-spacing: 0.14em;
    color: #e4e4e7;
    cursor: pointer;
    transition: background-color 140ms ease, border-color 140ms ease, color 140ms ease;
  }

  .restore-btn:hover:not(:disabled) {
    background: #27272f;
    border-color: rgba(255, 255, 255, 0.22);
  }

  .restore-btn.confirm {
    background: rgba(34, 197, 94, 0.16);
    border-color: rgba(74, 222, 128, 0.42);
    color: #86efac;
  }

  .restore-btn.cancel {
    background: transparent;
    color: #a1a1aa;
  }

  .restore-btn:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }

  .rename-banner {
    flex: 0 0 auto;
    padding: 8px 16px;
    border-bottom: 1px solid rgba(255, 255, 255, 0.06);
    background: rgba(96, 165, 250, 0.07);
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: 12px;
  }

  .rename-label {
    font-size: 9.5px;
    font-weight: 600;
    letter-spacing: 0.14em;
    color: #93c5fd;
  }

  .rename-old {
    color: #fca5a5;
    text-decoration: line-through;
  }

  .rename-arrow {
    color: #71717a;
  }

  .rename-new {
    color: #86efac;
    font-weight: 500;
  }

  .diff-scroll {
    flex: 1 1 auto;
    min-height: 0;
    overflow: auto;
    font-family: ui-monospace, 'Cascadia Code', 'JetBrains Mono', Consolas, monospace;
    font-size: 12px;
    line-height: 1.55;
  }

  .hunk-header {
    padding: 5px 14px;
    background: rgba(96, 165, 250, 0.08);
    border-top: 1px solid rgba(255, 255, 255, 0.05);
    border-bottom: 1px solid rgba(255, 255, 255, 0.05);
    color: #93c5fd;
    font-size: 11px;
    user-select: none;
  }

  .diff-row {
    display: grid;
    grid-template-columns: 44px 44px 20px minmax(0, 1fr);
    align-items: stretch;
    color: #a1a1aa;
  }

  .diff-row.row-add {
    background: rgba(34, 197, 94, 0.11);
    color: #dcfce7;
  }

  .diff-row.row-remove {
    background: rgba(239, 68, 68, 0.12);
    color: #fee2e2;
  }

  .ln {
    padding: 1px 8px 1px 4px;
    text-align: right;
    color: #52525b;
    font-size: 11px;
    user-select: none;
    border-right: 1px solid rgba(255, 255, 255, 0.04);
  }

  .row-add .ln {
    color: rgba(134, 239, 172, 0.6);
  }

  .row-remove .ln {
    color: rgba(252, 165, 165, 0.6);
  }

  .gutter {
    text-align: center;
    font-weight: 700;
    user-select: none;
  }

  .row-add .gutter {
    color: #4ade80;
  }

  .row-remove .gutter {
    color: #f87171;
  }

  .code-line {
    padding: 1px 14px 1px 4px;
    white-space: pre-wrap;
    word-break: break-word;
  }

  .seg-add {
    background: rgba(74, 222, 128, 0.28);
    color: #f0fdf4;
    border-radius: 3px;
    padding: 0 1px;
  }

  .seg-rem {
    background: rgba(248, 113, 113, 0.32);
    color: #fef2f2;
    border-radius: 3px;
    padding: 0 1px;
  }

  .empty-pane,
  .no-content-diff,
  .diff-error {
    flex: 1 1 auto;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    text-align: center;
    padding: 32px 20px;
    gap: 8px;
    color: #71717a;
    font-size: 12.5px;
  }

  .diff-error {
    color: #fca5a5;
  }

  .empty-kicker {
    font-size: 10px;
    font-weight: 600;
    letter-spacing: 0.18em;
    color: #52525b;
  }

  .empty-copy {
    margin: 0;
    max-width: 240px;
    font-size: 12px;
    line-height: 1.5;
  }
</style>
