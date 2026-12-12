<script lang="ts">
  import { tick } from 'svelte';

  let {
    open = false,
    query = '',
    caseSensitive = false,
    matchCount = 0,
    activeIndex = -1,
    placeholder = 'Find…',
    ariaLabel = 'Find in view',
    onQueryChange,
    onToggleCaseSensitive,
    onPrev,
    onNext,
    onClose,
  }: {
    open?: boolean;
    query: string;
    caseSensitive?: boolean;
    matchCount: number;
    activeIndex: number;
    placeholder?: string;
    ariaLabel?: string;
    onQueryChange: (next: string) => void;
    onToggleCaseSensitive?: () => void;
    onPrev: () => void;
    onNext: () => void;
    onClose: () => void;
  } = $props();

  let inputEl: HTMLInputElement | undefined = $state();

  export const focusAndSelect = async (): Promise<void> => {
    await tick();
    inputEl?.focus();
    inputEl?.select();
  };

  $effect(() => {
    if (open) {
      void focusAndSelect();
    }
  });

  const handleInputKeydown = (e: KeyboardEvent): void => {
    if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      onClose();
      return;
    }
    if (e.key === 'Enter' || e.key === 'F3') {
      e.preventDefault();
      e.stopPropagation();
      if (e.shiftKey) {
        onPrev();
      } else {
        onNext();
      }
      return;
    }
    if ((e.ctrlKey || e.metaKey) && !e.altKey && !e.shiftKey && e.key.toLowerCase() === 'f') {
      e.preventDefault();
      e.stopPropagation();
      inputEl?.select();
    }
  };

  const statusText = $derived.by(() => {
    if (!query) return '';
    if (matchCount === 0) return '0 / 0';
    return `${Math.max(0, activeIndex) + 1} / ${matchCount}`;
  });
</script>

{#if open}
  <div class="find-bar" role="search" aria-label={ariaLabel}>
    <div class="find-input-wrap">
      <svg class="find-icon" viewBox="0 0 14 14" fill="none" aria-hidden="true">
        <circle cx="6.25" cy="6.25" r="4.25" stroke="currentColor" stroke-width="1.35" />
        <line
          x1="9.4"
          y1="9.4"
          x2="12.5"
          y2="12.5"
          stroke="currentColor"
          stroke-width="1.35"
          stroke-linecap="round"
        />
      </svg>
      <input
        bind:this={inputEl}
        type="text"
        class="find-input"
        {placeholder}
        aria-label={placeholder}
        value={query}
        oninput={(e) => onQueryChange((e.currentTarget as HTMLInputElement).value)}
        onkeydown={handleInputKeydown}
      />
      {#if statusText}
        <span class="find-count" class:empty={matchCount === 0} aria-live="polite">
          {statusText}
        </span>
      {/if}
    </div>

    {#if onToggleCaseSensitive}
      <button
        type="button"
        class="find-btn case-btn"
        class:active={caseSensitive}
        aria-pressed={caseSensitive}
        title="Match case"
        aria-label="Match case"
        onclick={onToggleCaseSensitive}
      >
        Aa
      </button>
    {/if}

    <div class="find-nav" role="group" aria-label="Match navigation">
      <button
        type="button"
        class="find-btn"
        disabled={matchCount === 0}
        title="Previous match (Shift+Enter)"
        aria-label="Previous match"
        onclick={onPrev}
      >
        <svg viewBox="0 0 14 14" fill="none" aria-hidden="true">
          <path
            d="M3.5 8.75L7 5.25l3.5 3.5"
            stroke="currentColor"
            stroke-width="1.45"
            stroke-linecap="round"
            stroke-linejoin="round"
          />
        </svg>
      </button>
      <button
        type="button"
        class="find-btn"
        disabled={matchCount === 0}
        title="Next match (Enter)"
        aria-label="Next match"
        onclick={onNext}
      >
        <svg viewBox="0 0 14 14" fill="none" aria-hidden="true">
          <path
            d="M3.5 5.25L7 8.75l3.5-3.5"
            stroke="currentColor"
            stroke-width="1.45"
            stroke-linecap="round"
            stroke-linejoin="round"
          />
        </svg>
      </button>
    </div>

    <button
      type="button"
      class="find-btn close-btn"
      title="Close find (Esc)"
      aria-label="Close find"
      onclick={onClose}
    >
      <svg viewBox="0 0 12 12" fill="none" aria-hidden="true">
        <line
          x1="2.5"
          y1="2.5"
          x2="9.5"
          y2="9.5"
          stroke="currentColor"
          stroke-width="1.45"
          stroke-linecap="round"
        />
        <line
          x1="9.5"
          y1="2.5"
          x2="2.5"
          y2="9.5"
          stroke="currentColor"
          stroke-width="1.45"
          stroke-linecap="round"
        />
      </svg>
    </button>
  </div>
{/if}

<style>
  .find-bar {
    position: absolute;
    top: 12px;
    right: 18px;
    z-index: 32;
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 6px 8px;
    border-radius: 12px;
    background: linear-gradient(180deg, #1d1d22 0%, #151519 100%);
    border: 1px solid rgba(255, 255, 255, 0.1);
    box-shadow:
      0 14px 36px rgba(0, 0, 0, 0.62),
      0 1px 0 rgba(255, 255, 255, 0.06) inset;
    backdrop-filter: blur(10px);
    animation: find-bar-in 120ms ease-out;
  }

  @keyframes find-bar-in {
    from {
      opacity: 0;
      transform: translateY(-4px);
    }
    to {
      opacity: 1;
      transform: translateY(0);
    }
  }

  .find-input-wrap {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    height: 28px;
    padding: 0 9px;
    border-radius: 8px;
    background: #0d0d10;
    border: 1px solid #09090b;
    box-shadow:
      inset 0 1px 3px rgba(0, 0, 0, 0.65),
      0 1px 0 rgba(255, 255, 255, 0.06);
    transition: border-color 140ms ease;
  }

  .find-input-wrap:focus-within {
    border-color: rgba(245, 158, 11, 0.45);
  }

  .find-icon {
    width: 12px;
    height: 12px;
    color: #71717a;
    flex: 0 0 auto;
  }

  .find-input {
    width: 188px;
    border: none;
    background: transparent;
    color: #f4f4f5;
    font: inherit;
    font-size: 12.5px;
    outline: none;
  }

  .find-input::placeholder {
    color: #52525b;
  }

  .find-count {
    flex: 0 0 auto;
    font-size: 10.5px;
    font-weight: 600;
    letter-spacing: 0.04em;
    font-variant-numeric: tabular-nums;
    color: #a1a1aa;
    padding-left: 6px;
    border-left: 1px solid rgba(255, 255, 255, 0.08);
    user-select: none;
  }

  .find-count.empty {
    color: #f87171;
  }

  .find-nav {
    display: inline-flex;
    align-items: center;
    gap: 3px;
  }

  .find-btn {
    width: 26px;
    height: 26px;
    padding: 0;
    border-radius: 7px;
    background: #141417;
    border: 1px solid #09090b;
    box-shadow:
      inset 0 1px 2px rgba(0, 0, 0, 0.45),
      0 1px 0 rgba(255, 255, 255, 0.05);
    color: #a1a1aa;
    font: inherit;
    font-size: 10.5px;
    font-weight: 600;
    letter-spacing: 0.02em;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    cursor: pointer;
    user-select: none;
    transition:
      color 130ms ease,
      background-color 130ms ease,
      border-color 130ms ease,
      opacity 130ms ease;
  }

  .find-btn svg {
    width: 12px;
    height: 12px;
  }

  .find-btn:hover:not(:disabled) {
    color: #f4f4f5;
    background: #1d1d23;
    border-color: rgba(255, 255, 255, 0.14);
  }

  .find-btn:disabled {
    opacity: 0.32;
    cursor: default;
  }

  .case-btn {
    width: auto;
    padding: 0 7px;
  }

  .case-btn.active {
    color: #fbbf24;
    background: rgba(245, 158, 11, 0.14);
    border-color: rgba(245, 158, 11, 0.42);
  }

  .close-btn:hover {
    color: #f4f4f5;
  }
</style>
