<script lang="ts">
  import type { ProviderUsage } from '../bindings/steel/internal/agent/models.js';
  import { providerMeta } from './agentMeta.js';
  import { formatResetCountdown, formatUsagePct, ringDash } from './usageMeta.js';

  let {
    providerId,
    usage = null,
    loading = false,
    onRefresh,
  }: {
    providerId: string;
    usage?: ProviderUsage | null;
    loading?: boolean;
    onRefresh?: () => void;
  } = $props();

  const isDual = $derived(usage ? usage.dualRing : providerId === 'gemini' || providerId === 'claude' || providerId === 'openai');
  const available = $derived(Boolean(usage?.available));
  const pLabel = $derived(providerMeta(providerId, providerId).label);

  // Outer 5-hour session ring (light blue) & inner weekly ring (light orange) for Gemini & Claude.
  const OUTER_R = 9.5;
  const INNER_R = 5.5;
  const SINGLE_R = 8.4;

  const sessionPct = $derived(available ? (usage?.sessionUsedPct ?? 0) : 0);
  const weeklyPct = $derived(available ? (usage?.weeklyUsedPct ?? 0) : 0);
  const overallPct = $derived(available ? (usage?.overallUsedPct ?? 0) : 0);

  const outerArc = $derived(ringDash(OUTER_R, sessionPct));
  const innerArc = $derived(ringDash(INNER_R, weeklyPct));
  const singleArc = $derived(ringDash(SINGLE_R, overallPct));

  const sessionReset = $derived(formatResetCountdown(usage?.sessionResetsAt ?? ''));
  const weeklyReset = $derived(formatResetCountdown(usage?.weeklyResetsAt ?? ''));
  const overallReset = $derived(formatResetCountdown(usage?.overallResetsAt ?? ''));

  const ariaSummary = $derived.by(() => {
    if (!available) return `${pLabel} usage unavailable; click to refresh`;
    if (isDual) {
      return `${pLabel} usage: 5-hour session ${formatUsagePct(sessionPct)} used, weekly limit ${formatUsagePct(weeklyPct)} used`;
    }
    return `${pLabel} overall usage: ${formatUsagePct(overallPct)} used`;
  });
</script>

<div class="usage-wrap">
  <button
    type="button"
    class="usage-btn"
    class:loading
    class:unavailable={!available && !loading}
    aria-label={ariaSummary}
    onmousedown={(e) => e.preventDefault()}
    onclick={() => onRefresh?.()}
  >
    <svg class="rings" viewBox="0 0 24 24" fill="none" aria-hidden="true">
      {#if isDual}
        <!-- Outer track & arc: 5-hour session (light blue) -->
        <circle class="track track-session" cx="12" cy="12" r={OUTER_R} stroke-width="2.1" />
        {#if outerArc.visible}
          <circle
            class="arc arc-session"
            cx="12"
            cy="12"
            r={OUTER_R}
            stroke-width="2.1"
            stroke-dasharray={outerArc.circumference}
            stroke-dashoffset={outerArc.offset}
            stroke-linecap={sessionPct >= 99.5 ? 'butt' : 'round'}
            transform="rotate(-90 12 12)"
          />
        {/if}

        <!-- Inner track & arc: weekly limit (light orange) -->
        <circle class="track track-weekly" cx="12" cy="12" r={INNER_R} stroke-width="2.1" />
        {#if innerArc.visible}
          <circle
            class="arc arc-weekly"
            cx="12"
            cy="12"
            r={INNER_R}
            stroke-width="2.1"
            stroke-dasharray={innerArc.circumference}
            stroke-dashoffset={innerArc.offset}
            stroke-linecap={weeklyPct >= 99.5 ? 'butt' : 'round'}
            transform="rotate(-90 12 12)"
          />
        {/if}
      {:else}
        <!-- Single ring: overall subscription usage (Cursor) -->
        <circle class="track track-overall" cx="12" cy="12" r={SINGLE_R} stroke-width="2.3" />
        {#if singleArc.visible}
          <circle
            class="arc arc-overall"
            cx="12"
            cy="12"
            r={SINGLE_R}
            stroke-width="2.3"
            stroke-dasharray={singleArc.circumference}
            stroke-dashoffset={singleArc.offset}
            stroke-linecap={overallPct >= 99.5 ? 'butt' : 'round'}
            transform="rotate(-90 12 12)"
          />
        {/if}
      {/if}
    </svg>
  </button>

  <div class="usage-popover" role="tooltip">
    <div class="pop-header">
      <span class="pop-title">{pLabel} Usage</span>
      {#if loading}
        <span class="pop-status">Updating...</span>
      {/if}
    </div>

    {#if available}
      {#if isDual}
        <div class="pop-row">
          <span class="dot dot-session"></span>
          <span class="row-label">5-hr session</span>
          <span class="row-val">{formatUsagePct(sessionPct)}</span>
        </div>
        {#if sessionReset}
          <div class="pop-sub">{sessionReset}</div>
        {/if}

        <div class="pop-row">
          <span class="dot dot-weekly"></span>
          <span class="row-label">Weekly limit</span>
          <span class="row-val">{formatUsagePct(weeklyPct)}</span>
        </div>
        {#if weeklyReset}
          <div class="pop-sub">{weeklyReset}</div>
        {/if}
      {:else}
        <div class="pop-row">
          <span class="dot dot-overall"></span>
          <span class="row-label">Overall</span>
          <span class="row-val">{formatUsagePct(overallPct)}</span>
        </div>
        {#if overallReset}
          <div class="pop-sub">{overallReset}</div>
        {/if}
        {#if usage?.summary}
          <div class="pop-note">{usage.summary}</div>
        {/if}
      {/if}
    {:else if loading}
      <div class="pop-note">Checking subscription usage...</div>
    {:else}
      <div class="pop-note">{usage?.error || 'Usage unavailable'}</div>
    {/if}

    <div class="pop-hint">Click to refresh</div>
  </div>
</div>

<style>
  .usage-wrap {
    position: relative;
    display: inline-flex;
    align-items: center;
    flex: 0 0 auto;
  }

  .usage-btn {
    width: 22px;
    height: 22px;
    padding: 0;
    border: none;
    border-radius: 999px;
    background: transparent;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    cursor: pointer;
    transition: transform 120ms ease, opacity 160ms ease;
  }

  .usage-btn:hover {
    transform: scale(1.06);
  }

  .usage-btn:active {
    transform: scale(0.95);
  }

  .usage-btn:focus-visible {
    outline: 1px solid rgba(255, 255, 255, 0.25);
    outline-offset: 1px;
  }

  .usage-btn.unavailable {
    opacity: 0.45;
  }

  .usage-btn.loading .rings {
    animation: usage-pulse 1.1s ease-in-out infinite;
  }

  @keyframes usage-pulse {
    0%, 100% {
      opacity: 0.55;
    }
    50% {
      opacity: 1;
    }
  }

  .rings {
    width: 20px;
    height: 20px;
    overflow: visible;
  }

  .track-session {
    stroke: rgba(125, 211, 252, 0.16);
  }

  .arc-session {
    stroke: #7dd3fc;
    filter: drop-shadow(0 0 2.5px rgba(125, 211, 252, 0.48));
    transition: stroke-dashoffset 320ms cubic-bezier(0.22, 1, 0.36, 1);
  }

  .track-weekly {
    stroke: rgba(253, 186, 116, 0.16);
  }

  .arc-weekly {
    stroke: #fdba74;
    filter: drop-shadow(0 0 2.5px rgba(253, 186, 116, 0.48));
    transition: stroke-dashoffset 320ms cubic-bezier(0.22, 1, 0.36, 1);
  }

  .track-overall {
    stroke: rgba(203, 213, 225, 0.16);
  }

  .arc-overall {
    stroke: #cbd5e1;
    filter: drop-shadow(0 0 2.5px rgba(203, 213, 225, 0.4));
    transition: stroke-dashoffset 320ms cubic-bezier(0.22, 1, 0.36, 1);
  }

  .usage-popover {
    position: absolute;
    left: -4px;
    bottom: calc(100% + 10px);
    z-index: 45;
    min-width: 176px;
    padding: 9px 11px;
    border-radius: 9px;
    background: #16161a;
    border: 1px solid rgba(255, 255, 255, 0.08);
    box-shadow:
      0 10px 26px rgba(0, 0, 0, 0.68),
      inset 0 1px 0 rgba(255, 255, 255, 0.04);
    display: flex;
    flex-direction: column;
    gap: 5px;
    pointer-events: none;
    opacity: 0;
    transform: translateY(4px);
    transition: opacity 150ms ease, transform 150ms cubic-bezier(0.22, 1, 0.36, 1);
  }

  .usage-wrap:is(:hover, :focus-within) .usage-popover {
    opacity: 1;
    transform: translateY(0);
  }

  .pop-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding-bottom: 4px;
    border-bottom: 1px solid rgba(255, 255, 255, 0.06);
  }

  .pop-title {
    font-size: 11px;
    font-weight: 600;
    letter-spacing: 0.02em;
    color: #e4e4e7;
  }

  .pop-status {
    font-size: 10px;
    color: #71717a;
  }

  .pop-row {
    display: flex;
    align-items: center;
    gap: 7px;
    font-size: 11.5px;
    color: #d4d4d8;
    margin-top: 2px;
  }

  .dot {
    width: 6px;
    height: 6px;
    border-radius: 999px;
    flex: 0 0 auto;
  }

  .dot-session {
    background: #7dd3fc;
    box-shadow: 0 0 5px rgba(125, 211, 252, 0.65);
  }

  .dot-weekly {
    background: #fdba74;
    box-shadow: 0 0 5px rgba(253, 186, 116, 0.65);
  }

  .dot-overall {
    background: #cbd5e1;
    box-shadow: 0 0 5px rgba(203, 213, 225, 0.55);
  }

  .row-label {
    color: #a1a1aa;
    white-space: nowrap;
  }

  .row-val {
    margin-left: auto;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
    color: #f4f4f5;
  }

  .pop-sub {
    padding-left: 13px;
    margin-top: -3px;
    font-size: 10px;
    color: #71717a;
  }

  .pop-note {
    font-size: 10.5px;
    line-height: 1.35;
    color: #a1a1aa;
  }

  .pop-hint {
    margin-top: 3px;
    padding-top: 4px;
    border-top: 1px solid rgba(255, 255, 255, 0.05);
    font-size: 9.5px;
    color: #52525b;
  }
</style>
