<script lang="ts">
  import { tick, untrack } from 'svelte';
  import { SearchChatContent } from '../bindings/steel/internal/store/store.js';
  import type { ChatContentSearchHit } from '../bindings/steel/internal/store/models.js';
  import { formatShortAge, splitSnippetHighlights } from './threadSearch.js';

  let {
    open = false,
    onSelectHit,
    onClose,
  }: {
    open?: boolean;
    onSelectHit: (chatId: string, messageId: string) => void;
    onClose: () => void;
  } = $props();

  let query = $state('');
  let hits = $state<ChatContentSearchHit[]>([]);
  let loading = $state(false);
  let searchedQuery = $state('');
  let activeIndex = $state(0);
  let inputEl: HTMLInputElement | undefined = $state();
  let listEl: HTMLDivElement | undefined = $state();

  let searchSeq = 0;
  let debounceTimer: ReturnType<typeof setTimeout> | null = null;

  const runSearch = async (raw: string): Promise<void> => {
    const trimmed = raw.trim();
    const seq = ++searchSeq;
    if (!trimmed) {
      hits = [];
      searchedQuery = '';
      loading = false;
      activeIndex = 0;
      return;
    }

    loading = true;
    try {
      const results = (await SearchChatContent(trimmed, 60)) ?? [];
      if (seq !== searchSeq) return;
      hits = results;
      searchedQuery = trimmed;
      activeIndex = 0;
    } catch (err) {
      if (seq !== searchSeq) return;
      console.error(err);
      hits = [];
      searchedQuery = trimmed;
    } finally {
      if (seq === searchSeq) loading = false;
    }
  };

  const scheduleSearch = (raw: string): void => {
    if (debounceTimer) clearTimeout(debounceTimer);
    if (!raw.trim()) {
      void runSearch('');
      return;
    }
    debounceTimer = setTimeout(() => {
      void runSearch(raw);
    }, 120);
  };

  $effect(() => {
    if (!open) {
      if (debounceTimer) {
        clearTimeout(debounceTimer);
        debounceTimer = null;
      }
      return;
    }
    untrack(() => {
      activeIndex = 0;
      void tick().then(() => {
        inputEl?.focus();
        inputEl?.select();
      });
      if (query.trim()) {
        void runSearch(query);
      }
    });
  });

  const scrollActiveIntoView = (): void => {
    void tick().then(() => {
      const item = listEl?.querySelector<HTMLElement>('.cs-item.highlighted');
      item?.scrollIntoView({ block: 'nearest' });
    });
  };

  const selectHit = (hit: ChatContentSearchHit): void => {
    onSelectHit(hit.chatId, hit.messageId);
  };

  const handleKeydown = (e: KeyboardEvent): void => {
    if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      onClose();
      return;
    }
    if (e.key === 'ArrowDown') {
      if (hits.length === 0) return;
      e.preventDefault();
      activeIndex = (activeIndex + 1) % hits.length;
      scrollActiveIntoView();
      return;
    }
    if (e.key === 'ArrowUp') {
      if (hits.length === 0) return;
      e.preventDefault();
      activeIndex = (activeIndex - 1 + hits.length) % hits.length;
      scrollActiveIntoView();
      return;
    }
    if (e.key === 'Enter') {
      const target = hits[activeIndex];
      if (!target) return;
      e.preventDefault();
      selectHit(target);
    }
  };
</script>

{#if open}
  <div
    class="cs-backdrop"
    role="presentation"
    onclick={(e) => {
      if (e.target === e.currentTarget) onClose();
    }}
  >
    <div class="cs-modal" role="dialog" aria-modal="true" aria-label="Search all chat threads">
      <div class="cs-input-wrap">
        <svg class="cs-search-icon" viewBox="0 0 14 14" fill="none" aria-hidden="true">
          <circle cx="6.25" cy="6.25" r="4.25" stroke="currentColor" stroke-width="1.35" />
          <line x1="9.4" y1="9.4" x2="12.5" y2="12.5" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" />
        </svg>
        <input
          bind:this={inputEl}
          type="text"
          class="cs-input"
          placeholder="Search all threads…"
          aria-label="Search all threads"
          value={query}
          oninput={(e) => {
            query = (e.currentTarget as HTMLInputElement).value;
            scheduleSearch(query);
          }}
          onkeydown={handleKeydown}
        />
      </div>

      {#if query.trim()}
        <div class="cs-section-label">
          {#if loading}
            SEARCHING…
          {:else if hits.length > 0}
            MATCHING MESSAGES · {hits.length}
          {:else if searchedQuery}
            NO MATCHES
          {/if}
        </div>

        <div class="cs-list" bind:this={listEl} role="listbox" aria-label="Search results">
          {#each hits as hit, idx (`${hit.chatId}:${hit.messageId}`)}
            {@const segments = splitSnippetHighlights(hit.snippet, searchedQuery || query)}
            <button
              type="button"
              role="option"
              aria-selected={idx === activeIndex}
              class="cs-item"
              class:highlighted={idx === activeIndex}
              onmouseenter={() => (activeIndex = idx)}
              onclick={() => selectHit(hit)}
            >
              <div class="cs-item-head">
                <span class="cs-chat-title">{hit.chatTitle || 'Untitled chat'}</span>
                <span class="cs-role" class:is-user={hit.role === 'user'}>
                  {hit.role === 'user' ? 'YOU' : 'AGENT'}
                </span>
                {#if hit.projectName}
                  <span class="cs-project">{hit.projectName}</span>
                {/if}
                <span class="cs-age">{formatShortAge(hit.createdAt)}</span>
              </div>
              <p class="cs-snippet">
                {#each segments as seg, sIdx (sIdx)}
                  {#if seg.match}
                    <mark class="cs-mark">{seg.text}</mark>
                  {:else}
                    {seg.text}
                  {/if}
                {/each}
              </p>
            </button>
          {/each}

          {#if !loading && searchedQuery && hits.length === 0}
            <p class="cs-empty">No messages matched "{searchedQuery}".</p>
          {/if}
        </div>
      {:else}
        <p class="cs-hint">
          Search user prompts and assistant replies across all threads. Tool calls and thinking tokens are excluded.
        </p>
      {/if}
    </div>
  </div>
{/if}

<style>
  .cs-backdrop {
    position: fixed;
    inset: 0;
    z-index: 45;
    display: flex;
    align-items: flex-start;
    justify-content: center;
    padding: 12vh 20px 20px;
    background: rgba(9, 9, 11, 0.65);
    backdrop-filter: blur(4px);
  }

  .cs-modal {
    width: min(620px, 100%);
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

  .cs-input-wrap {
    position: relative;
    display: flex;
    align-items: center;
    border-bottom: 1px solid rgba(255, 255, 255, 0.07);
  }

  .cs-search-icon {
    position: absolute;
    left: 16px;
    width: 14px;
    height: 14px;
    color: #71717a;
    pointer-events: none;
  }

  .cs-input {
    width: 100%;
    height: 46px;
    padding: 0 16px 0 40px;
    border: none;
    background: transparent;
    color: #fafafa;
    font-size: 14.5px;
    outline: none;
  }

  .cs-input::placeholder {
    color: #52525b;
  }

  .cs-section-label {
    padding: 9px 14px 4px;
    font-size: 9.5px;
    font-weight: 600;
    letter-spacing: 0.14em;
    color: #71717a;
    user-select: none;
  }

  .cs-list {
    max-height: 380px;
    overflow-y: auto;
    padding: 4px 8px 8px;
    display: flex;
    flex-direction: column;
    gap: 3px;
  }

  .cs-item {
    width: 100%;
    display: flex;
    flex-direction: column;
    gap: 4px;
    padding: 9px 10px;
    border: none;
    border-radius: 8px;
    background: transparent;
    color: #d4d4d8;
    text-align: left;
    cursor: pointer;
    transition: background 100ms ease, color 100ms ease;
  }

  .cs-item.highlighted {
    background: #18181b;
    color: #f4f4f5;
    box-shadow: inset 0 0 0 1px rgba(255, 255, 255, 0.09);
  }

  .cs-item-head {
    display: flex;
    align-items: center;
    gap: 7px;
    min-width: 0;
  }

  .cs-chat-title {
    font-size: 13px;
    font-weight: 550;
    color: #e4e4e7;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
  }

  .cs-role {
    flex: 0 0 auto;
    font-size: 8.5px;
    font-weight: 650;
    letter-spacing: 0.1em;
    color: #a1a1aa;
    padding: 1px 5px;
    border-radius: 4px;
    border: 1px solid rgba(255, 255, 255, 0.08);
  }

  .cs-role.is-user {
    color: #c4b5fd;
    border-color: rgba(167, 139, 250, 0.25);
    background: rgba(167, 139, 250, 0.08);
  }

  .cs-project {
    flex: 0 1 auto;
    font-size: 10.5px;
    color: #71717a;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
  }

  .cs-age {
    flex: 0 0 auto;
    margin-left: auto;
    font-size: 10.5px;
    color: #52525b;
    font-variant-numeric: tabular-nums;
  }

  .cs-snippet {
    margin: 0;
    font-size: 12.5px;
    line-height: 1.45;
    color: #a1a1aa;
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
    word-break: break-word;
  }

  .cs-item.highlighted .cs-snippet {
    color: #d4d4d8;
  }

  .cs-mark {
    background: rgba(250, 204, 21, 0.22);
    color: #fef08a;
    border-radius: 3px;
    padding: 0 2px;
  }

  .cs-hint,
  .cs-empty {
    margin: 18px 16px;
    text-align: center;
    font-size: 12px;
    line-height: 1.5;
    color: #52525b;
  }
</style>
