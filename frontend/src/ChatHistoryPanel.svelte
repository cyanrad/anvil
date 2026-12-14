<script lang="ts">
  import { tick } from 'svelte';
  import {
    DeleteChat,
    ListGlobalChatHistory,
    ListProjectChats,
    RenameChat,
    SetChatPinned,
  } from '../bindings/steel/internal/store/store.js';
  import type {
    ChatSummary,
    ProjectChatGroup,
  } from '../bindings/steel/internal/store/models.js';
  import {
    loadCollapsedProjects,
    saveCollapsedProjects,
    toggleCollapsedProject,
  } from './historyCollapse.js';

  const MAX_TITLE_CHARS = 25;
  const INITIAL_UNPINNED_LIMIT = 5;

  let {
    open = false,
    activeChatId = null,
    runningChatIds = [],
    revision = 0,
    onSelectChat,
    onNewChat,
    onChatDeleted,
    onClose,
  }: {
    open?: boolean;
    activeChatId?: string | null;
    runningChatIds?: string[];
    revision?: number;
    onSelectChat: (chatId: string) => void;
    onNewChat: (projectId: string) => void;
    onChatDeleted?: (chatId: string) => void;
    onClose: () => void;
  } = $props();

  let groups = $state<ProjectChatGroup[]>([]);
  let loading = $state(false);
  let loadError = $state('');
  let busyId = $state<string | null>(null);

  let expandedProjects = $state<Record<string, boolean>>({});
  let expandedChatsByProject = $state<Record<string, ChatSummary[]>>({});
  let expandingProjectId = $state<string | null>(null);

  let collapsedProjects = $state<Set<string>>(
    loadCollapsedProjects(typeof localStorage !== 'undefined' ? localStorage : null),
  );

  const toggleCollapse = (projectId: string): void => {
    collapsedProjects = toggleCollapsedProject(collapsedProjects, projectId);
    saveCollapsedProjects(collapsedProjects, typeof localStorage !== 'undefined' ? localStorage : null);
  };

  let renamingId = $state<string | null>(null);
  let renameDraft = $state('');
  let renameInput: HTMLInputElement | undefined = $state();

  const nonEmptyGroups = $derived(
    groups.filter((g) => g.totalChats > 0 || (g.chats ?? []).length > 0),
  );

  const visibleChatsFor = (group: ProjectChatGroup): ChatSummary[] => {
    if (expandedProjects[group.projectId]) {
      return expandedChatsByProject[group.projectId] ?? group.chats ?? [];
    }
    return group.chats ?? [];
  };

  const fetchHistoryWithExpanded = async (): Promise<{
    nextGroups: ProjectChatGroup[];
    nextExpanded: Record<string, boolean>;
    nextExpandedChats: Record<string, ChatSummary[]>;
  }> => {
    const list = (await ListGlobalChatHistory(INITIAL_UNPINNED_LIMIT)) ?? [];
    const activeExpandedIds = list
      .filter((g) => expandedProjects[g.projectId] && g.unpinnedCount > INITIAL_UNPINNED_LIMIT)
      .map((g) => g.projectId);

    const nextExpanded: Record<string, boolean> = {};
    const nextExpandedChats: Record<string, ChatSummary[]> = {};
    if (activeExpandedIds.length > 0) {
      const results = await Promise.all(
        activeExpandedIds.map(async (projectId) => ({
          projectId,
          chats: (await ListProjectChats(projectId)) ?? [],
        })),
      );
      for (const entry of results) {
        nextExpanded[entry.projectId] = true;
        nextExpandedChats[entry.projectId] = entry.chats;
      }
    }

    return { nextGroups: list, nextExpanded, nextExpandedChats };
  };

  const refreshHistory = async (): Promise<void> => {
    try {
      const { nextGroups, nextExpanded, nextExpandedChats } = await fetchHistoryWithExpanded();
      groups = nextGroups;
      expandedProjects = nextExpanded;
      expandedChatsByProject = nextExpandedChats;
    } catch (err) {
      loadError = err instanceof Error ? err.message : String(err);
    }
  };

  const toggleExpand = async (projectId: string): Promise<void> => {
    if (expandingProjectId) return;
    if (expandedProjects[projectId]) {
      expandedProjects = { ...expandedProjects, [projectId]: false };
      return;
    }
    expandingProjectId = projectId;
    loadError = '';
    try {
      const allChats = (await ListProjectChats(projectId)) ?? [];
      expandedChatsByProject = { ...expandedChatsByProject, [projectId]: allChats };
      expandedProjects = { ...expandedProjects, [projectId]: true };
    } catch (err) {
      loadError = err instanceof Error ? err.message : String(err);
    } finally {
      expandingProjectId = null;
    }
  };

  // Refresh global history whenever the panel opens or a chat turn/title updates.
  $effect(() => {
    const _rev = revision;
    void _rev;
    if (!open) {
      renamingId = null;
      expandedProjects = {};
      expandedChatsByProject = {};
      expandingProjectId = null;
      return;
    }

    let cancelled = false;
    loading = true;
    loadError = '';
    fetchHistoryWithExpanded()
      .then(({ nextGroups, nextExpanded, nextExpandedChats }) => {
        if (!cancelled) {
          groups = nextGroups;
          expandedProjects = nextExpanded;
          expandedChatsByProject = nextExpandedChats;
        }
      })
      .catch((err) => {
        if (!cancelled) {
          loadError = err instanceof Error ? err.message : String(err);
        }
      })
      .finally(() => {
        if (!cancelled) {
          loading = false;
        }
      });

    return () => {
      cancelled = true;
    };
  });

  const startRename = async (e: MouseEvent, chat: ChatSummary): Promise<void> => {
    e.stopPropagation();
    if (busyId) return;
    renamingId = chat.id;
    renameDraft = chat.title;
    await tick();
    renameInput?.focus();
    renameInput?.select();
  };

  const cancelRename = (): void => {
    renamingId = null;
    renameDraft = '';
  };

  const commitRename = async (chat: ChatSummary): Promise<void> => {
    if (renamingId !== chat.id) return;
    const trimmed = renameDraft.trim();
    renamingId = null;
    if (!trimmed || trimmed === chat.title) {
      return;
    }
    busyId = chat.id;
    loadError = '';
    try {
      await RenameChat(chat.id, trimmed);
      await refreshHistory();
    } catch (err) {
      loadError = err instanceof Error ? err.message : String(err);
    } finally {
      busyId = null;
    }
  };

  const togglePin = async (e: MouseEvent, chat: ChatSummary): Promise<void> => {
    e.stopPropagation();
    if (busyId) return;
    busyId = chat.id;
    loadError = '';
    try {
      await SetChatPinned(chat.id, !chat.pinned);
      await refreshHistory();
    } catch (err) {
      loadError = err instanceof Error ? err.message : String(err);
    } finally {
      busyId = null;
    }
  };

  const removeChat = async (e: MouseEvent, chat: ChatSummary): Promise<void> => {
    e.stopPropagation();
    if (busyId) return;
    if (renamingId === chat.id) {
      renamingId = null;
    }
    busyId = chat.id;
    loadError = '';
    try {
      await DeleteChat(chat.id);
      onChatDeleted?.(chat.id);
      await refreshHistory();
    } catch (err) {
      loadError = err instanceof Error ? err.message : String(err);
    } finally {
      busyId = null;
    }
  };

  const handleKeydown = (e: KeyboardEvent): void => {
    if (open && e.key === 'Escape') {
      e.preventDefault();
      if (renamingId) {
        cancelRename();
      } else {
        onClose();
      }
    }
  };
</script>

<svelte:window onkeydown={handleKeydown} />

{#if open}
  <div class="scrim" role="presentation" onclick={onClose}></div>
{/if}

<aside class="history-panel" class:open aria-label="Global chat history" aria-hidden={!open}>
  <div class="panel-body" class:loading>
    {#if loadError}
      <p class="panel-error" role="alert">{loadError}</p>
    {:else if nonEmptyGroups.length === 0 && !loading}
      <p class="panel-empty">NO CHATS YET</p>
    {:else}
      {#each nonEmptyGroups as group (group.projectId)}
        {@const chats = visibleChatsFor(group)}
        {@const isExpanded = Boolean(expandedProjects[group.projectId])}
        {@const hasMore = group.unpinnedCount > INITIAL_UNPINNED_LIMIT}
        {@const isCollapsed = collapsedProjects.has(group.projectId)}
        {@const hasRunning = chats.some((c) => runningChatIds.includes(c.id))}
        <section class="project-card" class:collapsed={isCollapsed} aria-label={group.projectName}>
          <div class="card-head">
            <!-- The header body starts a new chat in this project; only the "+" lights up. -->
            <button
              type="button"
              class="head-main"
              aria-label={`New chat in ${group.projectName}`}
              title="New chat"
              tabindex={open ? 0 : -1}
              onclick={() => onNewChat(group.projectId)}
            >
              <span class="head-title">
                <span class="group-name">{group.projectName}</span>
                {#if isCollapsed && hasRunning}
                  <span class="chat-live-dot" aria-hidden="true"></span>
                {/if}
                <span class="etched-icon new-chat-icon" aria-hidden="true">
                  <svg viewBox="0 0 12 12" fill="none">
                    <line class="groove" x1="6" y1="2" x2="6" y2="10" />
                    <line class="groove" x1="2" y1="6" x2="10" y2="6" />
                    <line class="leds leds-plus" x1="6" y1="2" x2="6" y2="10" />
                    <line class="leds leds-plus" x1="2" y1="6" x2="10" y2="6" />
                  </svg>
                </span>
              </span>
              <span class="group-count" class:hidden={isCollapsed} aria-hidden={isCollapsed}>
                [ {group.totalChats} ]
              </span>
            </button>

            <button
              type="button"
              class="etched-icon collapse-btn"
              aria-label={isCollapsed ? `Expand ${group.projectName} chats` : `Collapse ${group.projectName} chats`}
              aria-expanded={!isCollapsed}
              title={isCollapsed ? 'Expand' : 'Collapse'}
              tabindex={open ? 0 : -1}
              onclick={() => toggleCollapse(group.projectId)}
            >
              <svg viewBox="0 0 12 12" fill="none" aria-hidden="true">
                <path class="groove" d="M2.5 4.25L6 7.75L9.5 4.25" />
                <path class="leds leds-chevron" d="M2.5 4.25L6 7.75L9.5 4.25" />
              </svg>
            </button>
          </div>

          <div class="card-body" inert={isCollapsed} aria-hidden={isCollapsed}>
            <div class="card-body-inner">
            <div class="chat-list" class:expanded={isExpanded}>
              {#each chats as chat (chat.id)}
                <div
                  class="chat-row"
                  class:active={chat.id === activeChatId}
                  class:running={runningChatIds.includes(chat.id)}
                >
                  {#if renamingId === chat.id}
                    <input
                      bind:this={renameInput}
                      bind:value={renameDraft}
                      type="text"
                      class="rename-input"
                      oninput={(e) => {
                        const input = e.currentTarget;
                        const chars = Array.from(input.value);
                        if (chars.length > MAX_TITLE_CHARS) input.value = chars.slice(0, MAX_TITLE_CHARS).join('');
                      }}
                      aria-label="Rename chat"
                      onblur={() => void commitRename(chat)}
                      onkeydown={(e) => {
                        if (e.key === 'Enter') {
                          e.preventDefault();
                          void commitRename(chat);
                        } else if (e.key === 'Escape') {
                          e.preventDefault();
                          e.stopPropagation();
                          cancelRename();
                        }
                      }}
                    />
                  {:else}
                    <button
                      type="button"
                      class="chat-select"
                      tabindex={open ? 0 : -1}
                      onclick={() => onSelectChat(chat.id)}
                      ondblclick={(e) => void startRename(e, chat)}
                    >
                      {#if runningChatIds.includes(chat.id)}
                        <span class="chat-live-dot" aria-label="Running"></span>
                      {/if}
                      <span class="chat-title" title={chat.title}>{chat.title}</span>
                    </button>
                  {/if}

                  <div class="row-actions">
                    <button
                      type="button"
                      class="etched-icon rename-btn"
                      class:active={renamingId === chat.id}
                      aria-label="Rename chat"
                      title="Rename"
                      disabled={busyId === chat.id}
                      tabindex={open ? 0 : -1}
                      onmousedown={(e) => e.preventDefault()}
                      onclick={(e) => void startRename(e, chat)}
                    >
                      <svg viewBox="0 0 12 12" fill="none" aria-hidden="true">
                        <path class="groove" d="M2 10L2.8 7.2L8.4 1.6L10.4 3.6L4.8 9.2Z" />
                        <path class="leds leds-rename" d="M2 10L2.8 7.2L8.4 1.6L10.4 3.6L4.8 9.2Z" />
                      </svg>
                    </button>

                    <button
                      type="button"
                      class="etched-icon pin-btn"
                      class:active={chat.pinned}
                      aria-label={chat.pinned ? 'Unpin chat' : 'Pin chat'}
                      aria-pressed={chat.pinned}
                      title={chat.pinned ? 'Unpin' : 'Pin'}
                      disabled={busyId === chat.id}
                      tabindex={open ? 0 : -1}
                      onclick={(e) => void togglePin(e, chat)}
                    >
                      <svg viewBox="0 0 12 12" fill="none" aria-hidden="true">
                        <path class="groove" d="M7.5 1.75L10.25 4.5L8.25 6.5L8 8.5L3.5 4L5.5 3.75Z" />
                        <line class="groove" x1="2" y1="10" x2="5.75" y2="6.25" />
                        <path class="leds leds-pin-head" d="M7.5 1.75L10.25 4.5L8.25 6.5L8 8.5L3.5 4L5.5 3.75Z" />
                        <line class="leds leds-pin-stem" x1="2" y1="10" x2="5.75" y2="6.25" />
                      </svg>
                    </button>

                    <button
                      type="button"
                      class="etched-icon delete-btn"
                      aria-label="Delete chat"
                      title="Delete"
                      disabled={busyId === chat.id}
                      tabindex={open ? 0 : -1}
                      onclick={(e) => void removeChat(e, chat)}
                    >
                      <svg viewBox="0 0 12 12" fill="none" aria-hidden="true">
                        <line class="groove" x1="2.5" y1="2.5" x2="9.5" y2="9.5" />
                        <line class="groove" x1="9.5" y1="2.5" x2="2.5" y2="9.5" />
                        <line class="leds leds-close" x1="2.5" y1="2.5" x2="9.5" y2="9.5" />
                        <line class="leds leds-close" x1="9.5" y1="2.5" x2="2.5" y2="9.5" />
                      </svg>
                    </button>
                  </div>
                </div>
              {/each}
            </div>

          {#if hasMore}
            <button
              type="button"
              class="show-more-btn"
              class:expanded={isExpanded}
              aria-label={isExpanded ? 'Show less' : 'Show more'}
              aria-expanded={isExpanded}
              title={isExpanded ? 'Show less' : 'Show more'}
              disabled={expandingProjectId === group.projectId}
              tabindex={open ? 0 : -1}
              onclick={() => void toggleExpand(group.projectId)}
            >
              <svg class="show-more-arrow" viewBox="0 0 12 12" fill="none" aria-hidden="true">
                <path class="groove" d="M2.5 4.25L6 7.75L9.5 4.25" />
                <path class="leds leds-chevron" d="M2.5 4.25L6 7.75L9.5 4.25" />
              </svg>
            </button>
          {/if}
            </div>
          </div>
        </section>
      {/each}
    {/if}
  </div>
</aside>

<style>
  /* Click-outside layer strictly below the titlebar so top-left buttons never move or block. */
  .scrim {
    position: fixed;
    top: 36px;
    left: 0;
    right: 0;
    bottom: 0;
    z-index: 24;
    background: rgba(9, 9, 11, 0.34);
  }

  /* Matte zinc-900 left plate so each recessed #141417 project square carves cleanly into it. */
  .history-panel {
    position: fixed;
    top: 42px;
    left: 12px;
    bottom: 12px;
    width: 288px;
    z-index: 26;
    display: flex;
    flex-direction: column;
    border-radius: 14px;
    background: var(--bg);
    border: 1px solid rgba(255, 255, 255, 0.07);
    box-shadow:
      0 22px 52px rgba(0, 0, 0, 0.72),
      inset 0 1px 0 rgba(255, 255, 255, 0.05);
    overflow: hidden;
    opacity: 0;
    transform: translateX(-18px);
    pointer-events: none;
    transition:
      opacity 200ms ease,
      transform 240ms cubic-bezier(0.22, 1, 0.36, 1);
  }

  .history-panel.open {
    opacity: 1;
    transform: translateX(0);
    pointer-events: auto;
  }

  .panel-body {
    flex: 1 1 auto;
    min-height: 0;
    overflow-y: auto;
    padding: 12px;
    display: flex;
    flex-direction: column;
    gap: 12px;
    transition: opacity 140ms ease;
  }

  .panel-body.loading {
    opacity: 0.65;
  }

  .panel-body::-webkit-scrollbar {
    width: 5px;
  }

  .panel-body::-webkit-scrollbar-track {
    background: transparent;
  }

  .panel-body::-webkit-scrollbar-thumb {
    background: #27272a;
    border-radius: 3px;
  }

  .panel-error {
    margin: 4px 2px;
    font-size: 12px;
    color: #f87171;
  }

  .panel-empty {
    margin: 14px 2px;
    font-size: 10.5px;
    letter-spacing: 0.14em;
    color: #52525b;
    text-align: center;
  }

  /* Each project sits inside its own recessed etched square block with Nothing-style header. */
  .project-card {
    flex: 0 0 auto;
    border-radius: 12px;
    background: #141417;
    border: 1px solid #09090b;
    box-shadow:
      inset 0 2px 5px rgba(0, 0, 0, 0.55),
      0 1px 0 rgba(255, 255, 255, 0.08);
    overflow: hidden;
    display: flex;
    flex-direction: column;
    transition:
      background-color 260ms cubic-bezier(0.22, 1, 0.36, 1),
      border-color 260ms cubic-bezier(0.22, 1, 0.36, 1),
      box-shadow 260ms cubic-bezier(0.22, 1, 0.36, 1);
  }

  .card-head {
    position: relative;
    display: flex;
    align-items: center;
    padding-right: 7px;
    user-select: none;
  }

  .card-head::before {
    content: '';
    position: absolute;
    inset: 0;
    pointer-events: none;
    background-image: radial-gradient(circle 0.7px at 50% 50%, rgba(255, 255, 255, 0.08) 100%, transparent 100%);
    background-size: 7px 7px;
    opacity: 1;
    transition: opacity 220ms cubic-bezier(0.22, 1, 0.36, 1);
  }

  .card-head > * {
    position: relative;
    z-index: 1;
  }

  .card-body {
    display: grid;
    grid-template-rows: 1fr;
    opacity: 1;
    transition:
      grid-template-rows 260ms cubic-bezier(0.22, 1, 0.36, 1),
      opacity 200ms ease;
  }

  .project-card.collapsed .card-body {
    grid-template-rows: 0fr;
    opacity: 0;
  }

  .card-body-inner {
    min-height: 0;
    overflow: hidden;
    display: flex;
    flex-direction: column;
    transform: translateY(0);
    transition: transform 260ms cubic-bezier(0.22, 1, 0.36, 1);
  }

  .project-card.collapsed .card-body-inner {
    transform: translateY(-6px);
  }

  @media (prefers-reduced-motion: reduce) {
    .project-card,
    .card-head::before,
    .card-body,
    .card-body-inner,
    .group-name,
    .group-count,
    .collapse-btn svg {
      transition: none;
    }
  }

  /* Bare button covering name, "+", and count; no box of its own. */
  .head-main {
    flex: 1 1 auto;
    min-width: 0;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 10px 6px 9px 12px;
    border: none;
    border-radius: 0;
    background: transparent;
    box-shadow: none;
    color: inherit;
    font: inherit;
    text-align: left;
    cursor: pointer;
  }

  .head-main:focus-visible {
    outline: none;
  }

  /* Collapsed: the card drops its pocket and the project reads as a carved word on the panel. */
  .project-card.collapsed {
    background: transparent;
    border-color: transparent;
    box-shadow: none;
  }

  .project-card.collapsed .card-head::before {
    opacity: 0;
  }

  .project-card.collapsed .group-name {
    color: #52525b;
    text-shadow:
      0 -1px 0 rgba(0, 0, 0, 0.95),
      0 0.75px 0 rgba(255, 255, 255, 0.13);
  }

  .head-title {
    min-width: 0;
    display: inline-flex;
    align-items: center;
    gap: 4px;
  }

  .group-name {
    font-size: 11.5px;
    font-weight: 700;
    letter-spacing: 0.1em;
    text-transform: uppercase;
    color: #d4d4d8;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    transition: color 220ms ease, text-shadow 220ms ease;
  }

  .group-count {
    flex: 0 0 auto;
    font-size: 10px;
    letter-spacing: 0.08em;
    color: #52525b;
    opacity: 1;
    transform: translateX(0);
    transition:
      opacity 180ms ease,
      transform 220ms cubic-bezier(0.22, 1, 0.36, 1);
  }

  .group-count.hidden {
    opacity: 0;
    transform: translateX(4px);
    pointer-events: none;
  }

  /* Shows up to 15 chat rows (27px each + 5px gaps + 18px vertical padding); scrolls if more exist. */
  .chat-list {
    padding: 8px 10px 10px;
    display: flex;
    flex-direction: column;
    gap: 5px;
    max-height: calc(15 * 27px + 14 * 5px + 18px);
    overflow-y: auto;
  }

  .chat-list::-webkit-scrollbar {
    width: 5px;
  }

  .chat-list::-webkit-scrollbar-track {
    background: transparent;
  }

  .chat-list::-webkit-scrollbar-thumb {
    background: #27272a;
    border-radius: 3px;
  }

  .chat-row {
    flex: 0 0 auto;
    width: 100%;
    height: 27px;
    padding: 3px 2px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
  }

  .chat-select {
    flex: 1 1 auto;
    min-width: 0;
    padding: 2px 0;
    border: none;
    background: transparent;
    display: flex;
    align-items: center;
    gap: 6px;
    text-align: left;
    cursor: pointer;
  }

  .chat-live-dot {
    width: 5px;
    height: 5px;
    flex: 0 0 auto;
    border-radius: 50%;
    background: #22c55e;
    box-shadow: 0 0 6px rgba(34, 197, 94, 0.8);
    animation: chat-live-pulse 1.5s ease-in-out infinite;
  }

  @keyframes chat-live-pulse {
    0%, 100% {
      opacity: 1;
    }
    50% {
      opacity: 0.35;
    }
  }

  .chat-select:focus-visible {
    outline: none;
  }

  .rename-input {
    flex: 1 1 auto;
    min-width: 0;
    height: 22px;
    padding: 0 6px;
    border-radius: 5px;
    background: #101013;
    border: 1px solid rgba(255, 255, 255, 0.14);
    box-shadow: inset 0 1px 3px rgba(0, 0, 0, 0.65);
    color: #f4f4f5;
    caret-color: #f4f4f5;
    font-size: 12px;
    font-weight: 500;
    outline: none;
  }

  /* Etched mid-zinc by default; glows white on hover and green LED for the open thread. */
  .chat-title {
    min-width: 0;
    font-size: 12.5px;
    font-weight: 500;
    line-height: 1.35;
    color: #71717a;
    text-shadow:
      0 -1px 0 rgba(0, 0, 0, 0.95),
      0 0.75px 0 rgba(255, 255, 255, 0.1);
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
    transition: color 160ms ease, text-shadow 160ms ease;
  }

  .chat-select:is(:hover, :focus-visible) .chat-title,
  .chat-row.active .chat-title {
    color: #e4e4e7;
    text-shadow:
      0 0 3px rgba(228, 228, 231, 0.35),
      0 0 7px rgba(161, 161, 170, 0.18);
  }

  /* Threads with a live agent run (green pulsing dot) read green, even when open or hovered. */
  .chat-row.running .chat-title {
    color: #86efac;
    text-shadow:
      0 0 3px rgba(134, 239, 172, 0.4),
      0 0 8px rgba(34, 197, 94, 0.3);
  }

  .row-actions {
    flex: 0 0 auto;
    display: inline-flex;
    align-items: center;
    gap: 2px;
  }

  /* Hidden by default; revealed on row hover/focus while pinned chats keep their green pin visible. */
  .etched-icon {
    width: 21px;
    height: 21px;
    padding: 0;
    border: none;
    background: transparent;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    cursor: pointer;
    opacity: 0;
    pointer-events: none;
    transition: opacity 150ms ease, transform 90ms ease;
  }

  .chat-row:is(:hover, :focus-within) .etched-icon,
  .head-main:is(:hover, :focus-visible) .new-chat-icon,
  .collapse-btn,
  .pin-btn.active {
    opacity: 1;
    pointer-events: auto;
  }

  .etched-icon:active:not(:disabled) {
    transform: translateY(0.5px);
  }

  .etched-icon:focus-visible {
    outline: 1px solid rgba(255, 255, 255, 0.22);
    outline-offset: -2px;
    border-radius: 4px;
  }

  .etched-icon:disabled {
    opacity: 0.4;
    cursor: default;
  }

  .etched-icon svg {
    width: 11px;
    height: 11px;
    overflow: visible;
  }

  .etched-icon .groove {
    stroke: #46464f;
    stroke-width: 1.45;
    stroke-linecap: round;
    stroke-linejoin: round;
    filter: drop-shadow(0 -1px 0 rgba(0, 0, 0, 0.95))
      drop-shadow(0 0.75px 0 rgba(255, 255, 255, 0.18));
    transition: stroke 180ms ease, opacity 180ms ease, filter 180ms ease;
  }

  .etched-icon .leds {
    stroke-width: 1.5;
    stroke-linecap: round;
    stroke-linejoin: round;
    opacity: 0;
    transition: opacity 180ms ease, stroke 180ms ease, filter 180ms ease;
  }

  /* Closed pencil outline P ~= 24.4 -> 12 symmetric LED dots */
  .leds-rename {
    stroke-dasharray: 0.01 2.02;
  }

  /* Closed pin head P ~= 19.6 -> 10 symmetric LED dots */
  .leds-pin-head {
    stroke-dasharray: 0.01 1.95;
  }

  /* Open pin stem L = 3.75*sqrt(2) ~= 5.303 -> 3 dots at 0..5.28 */
  .leds-pin-stem {
    stroke-dasharray: 0.01 2.63;
  }

  /* Open diagonal L = 7*sqrt(2) ~= 9.8995 -> 5 symmetric dots at 0..9.88 */
  .leds-close {
    stroke-dasharray: 0.01 2.46;
  }

  /* Open plus arm L = 8 -> 5 symmetric dots at 0..7.96; a dot exactly at L = 8 gets dropped by the renderer. */
  .leds-plus {
    stroke-dasharray: 0.01 1.98;
  }

  /* Header icon sits in the 11.5px uppercase title row; trim its box so the head height is unchanged. */
  .new-chat-icon {
    flex: 0 0 auto;
    width: 17px;
    height: 17px;
    margin: -3px 0;
  }

  .head-main:active .new-chat-icon {
    transform: translateY(0.5px);
  }

  /* Tail-less LED chevron: points up to collapse, down when collapsed to expand. */
  .collapse-btn {
    flex: 0 0 auto;
  }

  .collapse-btn svg {
    transform: rotate(180deg);
    transition: transform 260ms cubic-bezier(0.22, 1, 0.36, 1);
  }

  .project-card.collapsed .collapse-btn svg {
    transform: none;
  }

  /* Open chevron L = 7*sqrt(2) ~= 9.8995 -> 5 symmetric LED dots across both wings and apex */
  .collapse-btn .leds-chevron {
    stroke-dasharray: 0.01 2.46;
  }

  .collapse-btn:focus-visible {
    outline: none;
  }

  /* Rename: white-grey LED glow on hover, focus, or active edit; the header "+" lights while its row is hovered. */
  .rename-btn:is(:hover, :focus-visible, .active):not(:disabled) .groove,
  .collapse-btn:is(:hover, :focus-visible) .groove,
  .head-main:is(:hover, :focus-visible) .new-chat-icon .groove {
    stroke: #a1a1aa;
    opacity: 0.45;
    filter: drop-shadow(0 0 3px rgba(212, 212, 216, 0.4));
  }

  .rename-btn:is(:hover, :focus-visible, .active):not(:disabled) .leds,
  .collapse-btn:is(:hover, :focus-visible) .leds,
  .head-main:is(:hover, :focus-visible) .new-chat-icon .leds {
    opacity: 1;
    stroke: #f4f4f5;
    filter: drop-shadow(0 0 2px rgba(244, 244, 245, 0.95))
      drop-shadow(0 0 7px rgba(212, 212, 216, 0.6));
  }

  /* Pin: green LED glow on hover, focus, or persisted pinned state. */
  .pin-btn:is(:hover, :focus-visible, .active):not(:disabled) .groove {
    stroke: #22c55e;
    opacity: 0.4;
    filter: drop-shadow(0 0 3px rgba(34, 197, 94, 0.45));
  }

  .pin-btn:is(:hover, :focus-visible, .active):not(:disabled) .leds {
    opacity: 1;
    stroke: #86efac;
    filter: drop-shadow(0 0 2px rgba(134, 239, 172, 0.95))
      drop-shadow(0 0 7px rgba(34, 197, 94, 0.75));
  }

  /* Delete: red LED glow on hover, focus, or active press. */
  .delete-btn:is(:hover, :focus-visible, :active):not(:disabled) .groove {
    stroke: #ef4444;
    opacity: 0.4;
    filter: drop-shadow(0 0 3px rgba(239, 68, 68, 0.45));
  }

  .delete-btn:is(:hover, :focus-visible, :active):not(:disabled) .leds {
    opacity: 1;
    stroke: #fca5a5;
    filter: drop-shadow(0 0 2px rgba(252, 165, 165, 0.95))
      drop-shadow(0 0 7px rgba(239, 68, 68, 0.75));
  }

  /* Expand / collapse arrow button below the chat list. */
  .show-more-btn {
    width: 100%;
    padding: 2px 12px 8px;
    border: none;
    background: transparent;
    display: flex;
    align-items: center;
    justify-content: center;
    cursor: pointer;
  }

  .show-more-btn:focus-visible {
    outline: 1px solid rgba(255, 255, 255, 0.22);
    outline-offset: -2px;
  }

  .show-more-btn:disabled {
    opacity: 0.45;
    cursor: default;
  }

  .show-more-arrow {
    width: 11px;
    height: 11px;
    overflow: visible;
    transition: transform 180ms cubic-bezier(0.22, 1, 0.36, 1);
  }

  .show-more-btn.expanded .show-more-arrow {
    transform: rotate(180deg);
  }

  .show-more-arrow .groove {
    stroke: #46464f;
    stroke-width: 1.5;
    stroke-linecap: round;
    stroke-linejoin: round;
    filter: drop-shadow(0 -1px 0 rgba(0, 0, 0, 0.95))
      drop-shadow(0 0.75px 0 rgba(255, 255, 255, 0.18));
    transition: stroke 180ms ease, opacity 180ms ease, filter 180ms ease;
  }

  /* Open chevron L = 7*sqrt(2) ~= 9.8995 -> 5 symmetric LED dots across both wings and apex */
  .show-more-arrow .leds-chevron {
    stroke-width: 1.55;
    stroke-linecap: round;
    stroke-linejoin: round;
    stroke-dasharray: 0.01 2.46;
    opacity: 0;
    transition: opacity 180ms ease, stroke 180ms ease, filter 180ms ease;
  }

  .show-more-btn:is(:hover, :focus-visible):not(:disabled) .show-more-arrow .groove {
    stroke: #a1a1aa;
    opacity: 0.45;
    filter: drop-shadow(0 0 3px rgba(212, 212, 216, 0.4));
  }

  .show-more-btn:is(:hover, :focus-visible):not(:disabled) .show-more-arrow .leds {
    opacity: 1;
    stroke: #f4f4f5;
    filter: drop-shadow(0 0 2px rgba(244, 244, 245, 0.95))
      drop-shadow(0 0 7px rgba(212, 212, 216, 0.6));
  }
</style>
