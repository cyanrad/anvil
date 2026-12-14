<script lang="ts">
  import { tick } from 'svelte';
  import type { ThreadOutlineItem } from './threadOutline.js';

  let {
    sessionKey = '',
    items,
    activeMessageId = null,
    onJump,
  }: {
    sessionKey?: string;
    items: ThreadOutlineItem[];
    activeMessageId?: string | null;
    onJump: (messageId: string) => void;
  } = $props();

  let open = $state(true);
  let listEl: HTMLUListElement | undefined = $state();
  let lastSessionKey: string | null = null;
  let lastCount = 0;

  const scrollListToBottom = (): void => {
    if (!listEl) return;
    listEl.scrollTop = listEl.scrollHeight;
  };

  const keepActiveVisible = (messageId: string): void => {
    if (!listEl || !messageId) return;
    const rows = listEl.querySelectorAll<HTMLElement>('.etched-item[data-outline-id]');
    let target: HTMLElement | null = null;
    for (const row of rows) {
      if (row.dataset.outlineId === messageId) {
        target = row;
        break;
      }
    }
    if (!target) return;
    const listRect = listEl.getBoundingClientRect();
    const itemRect = target.getBoundingClientRect();
    const pad = 12;
    if (itemRect.bottom > listRect.bottom - pad) {
      listEl.scrollTop += itemRect.bottom - (listRect.bottom - pad);
    } else if (itemRect.top < listRect.top + pad) {
      listEl.scrollTop -= listRect.top + pad - itemRect.top;
    }
  };

  // Auto-scroll long outline lists to the bottom on open/thread switch and when new turns arrive.
  $effect(() => {
    const key = sessionKey;
    const count = items.length;
    const el = listEl;
    if (!el || count === 0) {
      lastCount = count;
      return;
    }
    const switched = key !== lastSessionKey;
    const grew = count > lastCount;
    const nearBottom = el.scrollHeight - el.scrollTop - el.clientHeight <= 48;
    const latestId = items[count - 1]?.messageId ?? null;
    lastSessionKey = key;
    lastCount = count;

    if (switched || (grew && (nearBottom || activeMessageId === latestId))) {
      void tick().then(() => {
        scrollListToBottom();
        requestAnimationFrame(scrollListToBottom);
      });
    }
  });

  // Keep the active message bullet scrolled into view inside the rail as the user scrolls the chat.
  $effect(() => {
    const activeId = activeMessageId;
    const isOpen = open;
    if (!isOpen || !activeId || !listEl) return;
    const latestId = items[items.length - 1]?.messageId ?? null;
    void tick().then(() => {
      if (activeId === latestId) {
        scrollListToBottom();
      } else {
        keepActiveVisible(activeId);
      }
    });
  });
</script>

{#if items.length > 0}
  <aside class="outline-rail" class:collapsed={!open} aria-label="Thread quick traversal">
    <button
      type="button"
      class="etched-rail-toggle"
      aria-expanded={open}
      onclick={() => (open = !open)}
    >
      <span class="etched-rail-title">MESSAGES</span>
      <span class="etched-rail-count">[ {items.length} ]</span>
      <svg
        class="etched-rail-chevron"
        class:open
        viewBox="0 0 12 12"
        fill="none"
        aria-hidden="true"
      >
        <path
          d="M2.5 4.25L6 7.75L9.5 4.25"
          stroke="currentColor"
          stroke-width="1.35"
          stroke-linecap="round"
          stroke-linejoin="round"
        />
      </svg>
    </button>

    <div class="etched-rail-body" inert={!open} aria-hidden={!open}>
      <div class="etched-rail-body-inner">
        <ul class="etched-list" bind:this={listEl}>
          {#each items as item, idx (item.messageId)}
            {@const isActive = item.messageId === activeMessageId}
            <li class="etched-row">
              <button
                type="button"
                class="etched-item"
                class:selected={isActive}
                data-outline-id={item.messageId}
                style="--i: {Math.min(idx, 10)}"
                title={item.fullText}
                onclick={() => onJump(item.messageId)}
              >
                <span class="socket-dot" aria-hidden="true"></span>
                <span class="item-name">{item.summary}</span>
              </button>
            </li>
          {/each}
        </ul>
      </div>
    </div>
  </aside>
{/if}

<style>
  /* Boxless etched quick-traversal list carved directly onto the zinc-900 right gutter. */
  .outline-rail {
    position: absolute;
    top: 16px;
    right: 20px;
    width: 210px;
    max-height: calc(100% - 96px);
    z-index: 6;
    display: flex;
    flex-direction: column;
  }

  .etched-rail-toggle {
    width: 100%;
    padding: 2px 2px 6px;
    border: none;
    background: transparent;
    display: flex;
    align-items: center;
    gap: 6px;
    cursor: pointer;
    user-select: none;
    color: #71717a;
    text-shadow:
      0 -1px 0 rgba(0, 0, 0, 0.9),
      0 0.75px 0 rgba(255, 255, 255, 0.1);
    transition: color 160ms ease, text-shadow 160ms ease;
  }

  .etched-rail-toggle:is(:hover, :focus-visible) {
    outline: none;
    color: #e4e4e7;
    text-shadow:
      0 0 3px rgba(228, 228, 231, 0.32),
      0 0 7px rgba(161, 161, 170, 0.16);
  }

  .etched-rail-title {
    font-size: 9.5px;
    font-weight: 600;
    letter-spacing: 0.14em;
    color: inherit;
  }

  .etched-rail-count {
    font-size: 9.5px;
    letter-spacing: 0.08em;
    font-variant-numeric: tabular-nums;
    color: #52525b;
    transition: color 160ms ease;
  }

  .etched-rail-toggle:is(:hover, :focus-visible) .etched-rail-count {
    color: #a1a1aa;
  }

  .etched-rail-chevron {
    margin-left: auto;
    width: 11px;
    height: 11px;
    color: #52525b;
    transform: rotate(-90deg);
    transition: transform 240ms cubic-bezier(0.22, 1, 0.36, 1), color 160ms ease;
  }

  .etched-rail-chevron.open {
    transform: rotate(0deg);
  }

  .etched-rail-toggle:is(:hover, :focus-visible) .etched-rail-chevron {
    color: #a1a1aa;
  }

  .etched-rail-body {
    display: grid;
    grid-template-rows: 1fr;
    opacity: 1;
    min-height: 0;
    transition:
      grid-template-rows 240ms cubic-bezier(0.22, 1, 0.36, 1),
      opacity 180ms ease;
  }

  .outline-rail.collapsed .etched-rail-body {
    grid-template-rows: 0fr;
    opacity: 0;
  }

  .etched-rail-body-inner {
    min-height: 0;
    overflow: hidden;
    display: flex;
    flex-direction: column;
  }

  /* Matching ProjectSelector.svelte's boxless etched list. */
  .etched-list {
    list-style: none;
    margin: 0;
    padding: 4px 2px 8px;
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 8px;
    overflow-y: auto;
    min-height: 0;
  }

  .etched-list::-webkit-scrollbar {
    width: 4px;
  }

  .etched-list::-webkit-scrollbar-track {
    background: transparent;
  }

  .etched-list::-webkit-scrollbar-thumb {
    background: #27272a;
    border-radius: 3px;
  }

  .etched-row {
    width: 100%;
    min-width: 0;
  }

  .etched-item {
    max-width: 100%;
    padding: 1px 0;
    border: none;
    background: transparent;
    display: inline-flex;
    align-items: center;
    gap: 8px;
    cursor: pointer;
    font: inherit;
    font-size: 12.5px;
    font-weight: 500;
    letter-spacing: 0.01em;
    color: #8b8b96;
    text-align: left;
    text-shadow:
      0 -1px 0 rgba(0, 0, 0, 0.85),
      0 0.75px 0 rgba(255, 255, 255, 0.09);
    user-select: none;
    opacity: 0;
    /* End inset at -12px so hover LED glow around the dot and text is never clipped. */
    clip-path: inset(-12px 100% -12px -12px);
    animation: etch-in 240ms cubic-bezier(0.22, 1, 0.36, 1) calc(var(--i) * 40ms) forwards;
    transition: color 160ms ease, text-shadow 160ms ease;
  }

  @keyframes etch-in {
    from {
      opacity: 0;
      clip-path: inset(-12px 100% -12px -12px);
    }
    to {
      opacity: 1;
      clip-path: inset(-12px -12px -12px -12px);
    }
  }

  .etched-item:focus-visible {
    outline: none;
  }

  .socket-dot {
    width: 5px;
    height: 5px;
    flex: 0 0 auto;
    border-radius: 50%;
    background: #2e2e36;
    box-shadow:
      inset 0 1px 1px rgba(0, 0, 0, 0.9),
      0 0.75px 0 rgba(255, 255, 255, 0.14);
    transition: background-color 160ms ease, box-shadow 160ms ease;
  }

  .etched-item.selected {
    color: #d4d4d8;
  }

  .etched-item.selected .socket-dot {
    background: #d4d4d8;
    box-shadow: 0 0 5px rgba(212, 212, 216, 0.55);
  }

  .etched-item:is(:hover, :focus-visible) {
    color: #f4f4f5;
    text-shadow:
      0 0 3px rgba(244, 244, 245, 0.3),
      0 0 7px rgba(161, 161, 170, 0.16);
  }

  .etched-item:is(:hover, :focus-visible) .socket-dot {
    background: #f4f4f5;
    box-shadow:
      0 0 3px rgba(244, 244, 245, 0.55),
      0 0 6px rgba(161, 161, 170, 0.24);
  }

  .item-name {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  /* Below 1240px dock cleanly in-flow above the chat as a horizontal etched list. */
  @media (max-width: 1239px) {
    .outline-rail {
      position: relative;
      top: auto;
      right: auto;
      flex: 0 0 auto;
      width: min(740px, 100%);
      max-height: 120px;
      margin-bottom: 10px;
      z-index: 2;
    }

    .etched-list {
      flex-direction: row;
      flex-wrap: wrap;
      gap: 8px 14px;
      padding: 2px 2px 6px;
      max-height: 82px;
    }

    .etched-row {
      width: auto;
      max-width: 100%;
    }

    .item-name {
      max-width: 200px;
    }
  }

  @media (prefers-reduced-motion: reduce) {
    .etched-item {
      animation: none;
      opacity: 1;
      clip-path: none;
    }

    .etched-rail-body,
    .etched-rail-chevron {
      transition: none;
    }
  }
</style>
