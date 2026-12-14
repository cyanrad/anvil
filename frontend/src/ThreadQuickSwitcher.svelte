<script lang="ts">
  import { tick } from 'svelte';
  import { ListAllChats } from '../bindings/steel/internal/store/store.js';
  import type { ChatSwitchItem } from '../bindings/steel/internal/store/models.js';
  import { filterThreadsForQuickSwitch, formatShortAge } from './threadSearch.js';

  const RECENT_LIMIT = 5;

  let {
    open = false,
    activeChatId = null,
    runningChatIds = [],
    onSelectChat,
    onClose,
  }: {
    open?: boolean;
    activeChatId?: string | null;
    runningChatIds?: string[];
    onSelectChat: (chatId: string) => void;
    onClose: () => void;
  } = $props();

  let threads = $state<ChatSwitchItem[]>([]);
  let loading = $state(false);
  let query = $state('');
  let activeIndex = $state(0);
  let inputEl: HTMLInputElement | undefined = $state();
  let listEl: HTMLDivElement | undefined = $state();
  let loadSeq = 0;

  const visibleThreads = $derived(
    filterThreadsForQuickSwitch(threads, query, RECENT_LIMIT, activeChatId),
  );

  $effect(() => {
    if (!open) return;
    query = '';
    activeIndex = 0;
    const seq = ++loadSeq;
    loading = true;
    void ListAllChats()
      .then((list) => {
        if (seq !== loadSeq) return;
        threads = list ?? [];
      })
      .catch((err) => {
        if (seq !== loadSeq) return;
        console.error(err);
        threads = [];
      })
      .finally(() => {
        if (seq === loadSeq) loading = false;
      });
    void tick().then(() => inputEl?.focus());
  });

  const scrollActiveIntoView = (): void => {
    void tick().then(() => {
      const item = listEl?.querySelector<HTMLElement>('.qs-item.highlighted');
      item?.scrollIntoView({ block: 'nearest' });
    });
  };

  const handleKeydown = (e: KeyboardEvent): void => {
    if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      onClose();
      return;
    }
    if (e.key === 'ArrowDown') {
      if (visibleThreads.length === 0) return;
      e.preventDefault();
      activeIndex = (activeIndex + 1) % visibleThreads.length;
      scrollActiveIntoView();
      return;
    }
    if (e.key === 'ArrowUp') {
      if (visibleThreads.length === 0) return;
      e.preventDefault();
      activeIndex = (activeIndex - 1 + visibleThreads.length) % visibleThreads.length;
      scrollActiveIntoView();
      return;
    }
    if (e.key === 'Enter') {
      const target = visibleThreads[activeIndex];
      if (!target) return;
      e.preventDefault();
      onSelectChat(target.id);
    }
  };
</script>

{#if open}
  <div
    class="qs-backdrop"
    role="presentation"
    onclick={(e) => {
      if (e.target === e.currentTarget) onClose();
    }}
  >
    <div class="qs-modal" role="dialog" aria-modal="true" aria-label="Quick switch thread">
      <div class="qs-input-wrap">
        <svg class="qs-search-icon" viewBox="0 0 14 14" fill="none" aria-hidden="true">
          <circle cx="6.25" cy="6.25" r="4.25" stroke="currentColor" stroke-width="1.35" />
          <line x1="9.4" y1="9.4" x2="12.5" y2="12.5" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" />
        </svg>
        <input
          bind:this={inputEl}
          type="text"
          class="qs-input"
          placeholder="Switch thread by title…"
          aria-label="Switch thread by title"
          value={query}
          oninput={(e) => {
            query = (e.currentTarget as HTMLInputElement).value;
            activeIndex = 0;
          }}
          onkeydown={handleKeydown}
        />
      </div>

      <div class="qs-section-label">
        {query.trim() ? 'MATCHING THREADS' : 'RECENT THREADS'}
      </div>

      <div class="qs-list" bind:this={listEl} role="listbox" aria-label="Threads">
        {#each visibleThreads as thread, idx (thread.id)}
          {@const isRunning = runningChatIds.includes(thread.id)}
          <button
            type="button"
            role="option"
            aria-selected={idx === activeIndex}
            class="qs-item"
            class:highlighted={idx === activeIndex}
            onmouseenter={() => (activeIndex = idx)}
            onclick={() => onSelectChat(thread.id)}
          >
            <span class="qs-item-main">
              {#if isRunning}
                <span class="qs-dot running" aria-hidden="true"></span>
              {/if}
              <span class="qs-item-title">{thread.title || 'Untitled chat'}</span>
            </span>
            <span class="qs-age">{formatShortAge(thread.updatedAt)}</span>
          </button>
        {/each}

        {#if !loading && visibleThreads.length === 0}
          <p class="qs-empty">
            {query.trim() ? `No threads matching "${query.trim()}".` : 'No recent threads yet.'}
          </p>
        {/if}
      </div>
    </div>
  </div>
{/if}

<style>
  .qs-backdrop {
    position: fixed;
    inset: 0;
    z-index: 45;
    display: flex;
    align-items: flex-start;
    justify-content: center;
    padding: 14vh 20px 20px;
    background: rgba(9, 9, 11, 0.65);
    backdrop-filter: blur(4px);
  }

  .qs-modal {
    width: min(500px, 100%);
    border-radius: 14px;
    background: #141417;
    border: 1px solid rgba(255, 255, 255, 0.12);
    box-shadow:
      0 24px 60px rgba(0, 0, 0, 0.72),
      inset 0 1px 0 rgba(255, 255, 255, 0.06);
    overflow: hidden;
    display: flex;
    flex-direction: column;
  }

  .qs-input-wrap {
    position: relative;
    display: flex;
    align-items: center;
    border-bottom: 1px solid rgba(255, 255, 255, 0.07);
  }

  .qs-search-icon {
    position: absolute;
    left: 16px;
    width: 14px;
    height: 14px;
    color: #71717a;
    pointer-events: none;
  }

  .qs-input {
    width: 100%;
    height: 46px;
    padding: 0 16px 0 40px;
    border: none;
    background: transparent;
    color: #fafafa;
    font-size: 14.5px;
    outline: none;
  }

  .qs-input::placeholder {
    color: #52525b;
  }

  .qs-section-label {
    padding: 9px 14px 4px;
    font-size: 9.5px;
    font-weight: 600;
    letter-spacing: 0.14em;
    color: #71717a;
    user-select: none;
  }

  .qs-list {
    max-height: 300px;
    overflow-y: auto;
    padding: 4px 8px 8px;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }

  .qs-item {
    width: 100%;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    padding: 9px 10px;
    border: none;
    border-radius: 8px;
    background: transparent;
    color: #d4d4d8;
    font-size: 13.5px;
    text-align: left;
    cursor: pointer;
    transition: background 100ms ease, color 100ms ease;
  }

  .qs-item.highlighted {
    background: #18181b;
    color: #f4f4f5;
    box-shadow: inset 0 0 0 1px rgba(255, 255, 255, 0.09);
  }

  .qs-item-main {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
  }

  .qs-dot {
    width: 6px;
    height: 6px;
    flex: 0 0 auto;
    border-radius: 50%;
  }

  .qs-dot.running {
    background: #4ade80;
    box-shadow: 0 0 6px rgba(74, 222, 128, 0.7);
  }

  .qs-item-title {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
  }

  .qs-age {
    flex: 0 0 auto;
    font-size: 10.5px;
    color: #52525b;
    font-variant-numeric: tabular-nums;
  }

  .qs-empty {
    margin: 14px 8px;
    text-align: center;
    font-size: 12px;
    color: #52525b;
  }
</style>
