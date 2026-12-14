<script lang="ts">
  import IconButton from './IconButton.svelte';
  import { providerMeta } from './agentMeta.js';
  import type { QueuedMessage } from './messageQueue.js';

  let {
    items,
    streaming = false,
    canEdit = false,
    onSendEarly,
    onEdit,
    onMove,
    onRemove,
    onClear,
  }: {
    items: QueuedMessage[];
    streaming?: boolean;
    canEdit?: boolean;
    onSendEarly: (id: string) => void;
    onEdit: (id: string) => void;
    onMove: (id: string, step: -1 | 1) => void;
    onRemove: (id: string) => void;
    onClear: () => void;
  } = $props();
</script>

{#if items.length > 0}
  <section class="queue-shell" aria-label="Queued messages">
    <header class="queue-head">
      <div class="queue-title-wrap">
        <span class="queue-title">QUEUED</span>
        <span class="queue-count">[ {items.length} ]</span>
      </div>
      <IconButton compact danger icon="clear" label="Clear all queued messages" onclick={onClear} />
    </header>

    <div class="queue-list">
      {#each items as item, idx (item.id)}
        {@const pm = providerMeta(item.providerId, item.providerId)}
        {@const imgCount = item.attachments?.length ?? 0}
        {@const displayText = item.text || (imgCount > 0 ? `${imgCount} image${imgCount === 1 ? '' : 's'}` : '')}
        <div class="queue-row">
          <span class="queue-index" aria-hidden="true">{idx + 1}.</span>
          {#if items.length > 1}
            <div class="queue-actions">
              {#each ([-1, 1] as const) as step}
                {@const direction = step === -1 ? 'up' : 'down'}
                <button
                  type="button"
                  class="queue-icon move-btn"
                  aria-label={`Move queued message ${idx + 1} ${direction}`}
                  title={`Move ${direction} in queue`}
                  disabled={idx + step < 0 || idx + step >= items.length}
                  onclick={() => onMove(item.id, step)}
                >
                  <svg viewBox="0 0 12 12" fill="none" aria-hidden="true">
                    <path class="groove" d={step === -1 ? 'M2 8L6 4L10 8' : 'M2 4L6 8L10 4'} />
                  </svg>
                </button>
              {/each}
            </div>
          {/if}

          {#if imgCount > 0}
            <span class="queue-img-badge" title={`${imgCount} attached image${imgCount === 1 ? '' : 's'}`}>
              {imgCount} IMG
            </span>
          {/if}

          {#if canEdit}
            <button
              type="button"
              class="queue-text editable"
              title="Click to edit: {displayText}"
              onclick={() => onEdit(item.id)}
            >
              {displayText}
            </button>
          {:else}
            <span class="queue-text" title={displayText}>{displayText}</span>
          {/if}

          <span class="queue-model" style="--accent: {pm.color}" title="{pm.label} / {item.modelName}">
            <span class="model-dot" aria-hidden="true"></span>
            <span class="model-name">{item.modelName}</span>
          </span>

          <div class="queue-actions">
            <button
              type="button"
              class="queue-icon send-now-btn"
              aria-label={streaming ? 'Send now and interrupt current run' : 'Send now'}
              title={streaming ? 'Send now (interrupts current run)' : 'Send now'}
              onclick={() => onSendEarly(item.id)}
            >
              <svg viewBox="0 0 12 12" fill="none" aria-hidden="true">
                <line class="groove" x1="6" y1="9.75" x2="6" y2="2.25" />
                <path class="groove" d="M2.75 5.5L6 2.25L9.25 5.5" />
                <line class="leds leds-up-shaft" x1="6" y1="9.75" x2="6" y2="2.25" />
                <path class="leds leds-up-head" d="M2.75 5.5L6 2.25L9.25 5.5" />
              </svg>
            </button>

            <button
              type="button"
              class="queue-icon remove-btn"
              aria-label="Remove queued message"
              title="Remove"
              onclick={() => onRemove(item.id)}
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
  </section>
{/if}

<style>
  .queue-shell {
    width: 100%;
    margin-bottom: 8px;
    border-radius: 10px;
    background: #141417;
    border: 1px solid #09090b;
    box-shadow:
      inset 0 2px 5px rgba(0, 0, 0, 0.55),
      0 1px 0 rgba(255, 255, 255, 0.08);
    overflow: hidden;
  }

  .queue-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 6px 12px;
    border-bottom: 1px solid rgba(255, 255, 255, 0.05);
    background-image: radial-gradient(circle 0.65px at 50% 50%, rgba(255, 255, 255, 0.07) 100%, transparent 100%);
    background-size: 7px 7px;
    user-select: none;
  }

  .queue-title-wrap {
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }

  .queue-title {
    font-size: 10px;
    font-weight: 700;
    letter-spacing: 0.12em;
    color: #a1a1aa;
  }

  .queue-count {
    font-size: 10px;
    letter-spacing: 0.08em;
    color: #52525b;
  }

  .queue-list {
    max-height: 132px;
    overflow-y: auto;
    padding: 6px 10px;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }

  .queue-list::-webkit-scrollbar {
    width: 5px;
  }

  .queue-list::-webkit-scrollbar-track {
    background: transparent;
  }

  .queue-list::-webkit-scrollbar-thumb {
    background: #27272a;
    border-radius: 3px;
  }

  .queue-row {
    display: flex;
    align-items: center;
    gap: 8px;
    min-height: 24px;
    padding: 1px 2px;
  }

  .queue-index {
    flex: 0 0 auto;
    font-size: 11px;
    font-weight: 600;
    color: #52525b;
    user-select: none;
  }

  .queue-img-badge {
    flex: 0 0 auto;
    padding: 1px 5px;
    border-radius: 4px;
    background: rgba(192, 132, 252, 0.14);
    border: 1px solid rgba(192, 132, 252, 0.3);
    color: #e9d5ff;
    font-size: 9px;
    font-weight: 600;
    letter-spacing: 0.08em;
    user-select: none;
  }

  .queue-text {
    flex: 1 1 auto;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 12.5px;
    color: #a1a1aa;
    text-align: left;
  }

  button.queue-text.editable {
    padding: 0;
    border: none;
    background: transparent;
    cursor: pointer;
    transition: color 150ms ease;
  }

  button.queue-text.editable:is(:hover, :focus-visible) {
    outline: none;
    color: #e4e4e7;
  }

  .queue-model {
    flex: 0 0 auto;
    display: inline-flex;
    align-items: center;
    gap: 5px;
    font-size: 10.5px;
    color: #52525b;
    user-select: none;
  }

  .model-dot {
    width: 5px;
    height: 5px;
    border-radius: 50%;
    background: var(--accent);
    opacity: 0.8;
  }

  .queue-actions {
    flex: 0 0 auto;
    display: inline-flex;
    align-items: center;
    gap: 2px;
  }

  .queue-icon {
    width: 22px;
    height: 22px;
    padding: 0;
    border: none;
    background: transparent;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    cursor: pointer;
    transition: transform 90ms ease;
  }

  .move-btn:disabled {
    opacity: 0.3;
    cursor: default;
  }

  .move-btn:enabled:is(:hover, :focus-visible) .groove {
    stroke: #f4f4f5;
    filter: drop-shadow(0 0 3px rgba(244, 244, 245, 0.65));
  }

  .queue-icon:enabled:active {
    transform: translateY(0.5px);
  }

  .queue-icon:focus-visible {
    outline: 1px solid rgba(255, 255, 255, 0.22);
    outline-offset: -2px;
    border-radius: 4px;
  }

  .queue-icon svg {
    width: 11px;
    height: 11px;
    overflow: visible;
  }

  .queue-icon .groove {
    stroke: #52525b;
    stroke-width: 1.5;
    stroke-linecap: round;
    stroke-linejoin: round;
    filter: drop-shadow(0 -1px 0 rgba(0, 0, 0, 0.95))
      drop-shadow(0 0.75px 0 rgba(255, 255, 255, 0.18));
    transition: stroke 180ms ease, opacity 180ms ease, filter 180ms ease;
  }

  .queue-icon .leds {
    stroke-width: 1.55;
    stroke-linecap: round;
    stroke-linejoin: round;
    opacity: 0;
    transition: opacity 180ms ease, stroke 180ms ease, filter 180ms ease;
  }

  .leds-up-shaft {
    stroke-dasharray: 0.01 2.48;
  }

  .leds-up-head {
    stroke-dasharray: 0.01 2.28;
  }

  .leds-close {
    stroke-dasharray: 0.01 2.46;
  }

  /* Send now: green LED glow */
  .send-now-btn:is(:hover, :focus-visible) .groove {
    stroke: #22c55e;
    opacity: 0.45;
    filter: drop-shadow(0 0 3px rgba(34, 197, 94, 0.45));
  }

  .send-now-btn:is(:hover, :focus-visible) .leds {
    opacity: 1;
    stroke: #86efac;
    filter: drop-shadow(0 0 2px rgba(134, 239, 172, 0.95))
      drop-shadow(0 0 7px rgba(34, 197, 94, 0.75));
  }

  /* Remove: red LED glow */
  .remove-btn:is(:hover, :focus-visible) .groove {
    stroke: #ef4444;
    opacity: 0.4;
    filter: drop-shadow(0 0 3px rgba(239, 68, 68, 0.45));
  }

  .remove-btn:is(:hover, :focus-visible) .leds {
    opacity: 1;
    stroke: #fca5a5;
    filter: drop-shadow(0 0 2px rgba(252, 165, 165, 0.95))
      drop-shadow(0 0 7px rgba(239, 68, 68, 0.75));
  }
</style>
