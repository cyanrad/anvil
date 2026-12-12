<script lang="ts">
  import { onMount } from 'svelte';
  import { Window } from '@wailsio/runtime';
  import type { NotificationTone } from './notifications.js';

  export type AppView = 'home' | 'projects' | 'tasks' | 'git' | 'settings';

  let {
    view = 'home',
    historyOpen = false,
    notificationsOpen = false,
    notificationCount = 0,
    notificationTone = 'none',
    onNavigate,
    onToggleHistory,
    onToggleNotifications,
  }: {
    view?: AppView;
    historyOpen?: boolean;
    notificationsOpen?: boolean;
    notificationCount?: number;
    notificationTone?: NotificationTone;
    onNavigate: (next: AppView) => void;
    onToggleHistory: () => void;
    onToggleNotifications: () => void;
  } = $props();

  let isMaximised = $state(false);

  // Query native window state so the maximize/restore icon stays accurate after OS Snap or shortcuts.
  const syncMaximised = (): void => {
    Window.IsMaximised()
      .then((value) => {
        isMaximised = value;
      })
      .catch(() => {});
  };

  const toggleMaximise = (): void => {
    void Window.ToggleMaximise().then(syncMaximised);
  };

  onMount(() => {
    syncMaximised();
    window.addEventListener('resize', syncMaximised);
    return () => window.removeEventListener('resize', syncMaximised);
  });
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<header class="titlebar" ondblclick={toggleMaximise}>
  <div class="nav" ondblclick={(e) => e.stopPropagation()}>
    <button
      type="button"
      class="control control-nav"
      class:active={historyOpen}
      aria-label="Chat history"
      aria-pressed={historyOpen}
      onclick={onToggleHistory}
    >
      <svg viewBox="0 0 12 12" fill="none" aria-hidden="true">
        <rect class="groove" x="1.5" y="2" width="9" height="8" rx="0.5" />
        <line class="groove" x1="4.5" y1="2" x2="4.5" y2="10" />
        <rect class="leds leds-sidebar-box" x="1.5" y="2" width="9" height="8" rx="0.5" />
        <line class="leds leds-sidebar-rail" x1="4.5" y1="2" x2="4.5" y2="10" />
      </svg>
    </button>

    <button
      type="button"
      class="control control-nav"
      class:active={view === 'home'}
      aria-label="Home"
      title="Home (Ctrl+H)"
      aria-pressed={view === 'home'}
      onclick={() => onNavigate('home')}
    >
      <svg viewBox="0 0 12 12" fill="none" aria-hidden="true">
        <path class="groove" d="M1.5 6L6 2L10.5 6" />
        <path class="groove" d="M3 5.5V10H9V5.5" />
        <path class="leds leds-home-roof" d="M1.5 6L6 2L10.5 6" />
        <path class="leds leds-home-body" d="M3 5.5V10H9V5.5" />
      </svg>
    </button>

    <button
      type="button"
      class="control control-nav"
      class:active={view === 'projects'}
      aria-label="Projects"
      title="Projects (Ctrl+P)"
      aria-pressed={view === 'projects'}
      onclick={() => onNavigate('projects')}
    >
      <svg viewBox="0 0 12 12" fill="none" aria-hidden="true">
        <rect class="groove" x="1.5" y="1.5" width="3.5" height="3.5" rx="0.5" />
        <rect class="groove" x="7" y="1.5" width="3.5" height="3.5" rx="0.5" />
        <rect class="groove" x="1.5" y="7" width="3.5" height="3.5" rx="0.5" />
        <rect class="groove" x="7" y="7" width="3.5" height="3.5" rx="0.5" />
        <rect class="leds leds-grid" x="1.5" y="1.5" width="3.5" height="3.5" rx="0.5" />
        <rect class="leds leds-grid" x="7" y="1.5" width="3.5" height="3.5" rx="0.5" />
        <rect class="leds leds-grid" x="1.5" y="7" width="3.5" height="3.5" rx="0.5" />
        <rect class="leds leds-grid" x="7" y="7" width="3.5" height="3.5" rx="0.5" />
      </svg>
    </button>

    <button
      type="button"
      class="control control-nav"
      class:active={view === 'tasks'}
      aria-label="Tasks"
      title="Tasks (Ctrl+T)"
      aria-pressed={view === 'tasks'}
      onclick={() => onNavigate('tasks')}
    >
      <svg viewBox="0 0 12 12" fill="none" aria-hidden="true">
        <line class="groove" x1="2.25" y1="2" x2="2.25" y2="10" />
        <line class="groove" x1="6" y1="2" x2="6" y2="7" />
        <line class="groove" x1="9.75" y1="2" x2="9.75" y2="8.5" />
        <line class="leds leds-col-l" x1="2.25" y1="2" x2="2.25" y2="10" />
        <line class="leds leds-col-m" x1="6" y1="2" x2="6" y2="7" />
        <line class="leds leds-col-r" x1="9.75" y1="2" x2="9.75" y2="8.5" />
      </svg>
    </button>

    <button
      type="button"
      class="control control-nav"
      class:active={view === 'git'}
      aria-label="Git & GitHub"
      title="Git & GitHub"
      aria-pressed={view === 'git'}
      onclick={() => onNavigate('git')}
    >
      <svg viewBox="0 0 12 12" fill="none" aria-hidden="true">
        <circle class="groove" cx="3.25" cy="2.75" r="1.25" />
        <circle class="groove" cx="3.25" cy="9.25" r="1.25" />
        <circle class="groove" cx="8.75" cy="4.25" r="1.25" />
        <path class="groove" d="M3.25 4V8M3.25 7.25C3.25 5.6 8.75 6.4 8.75 5.5" />
        <circle class="leds leds-git-node" cx="3.25" cy="2.75" r="1.25" />
        <circle class="leds leds-git-node" cx="3.25" cy="9.25" r="1.25" />
        <circle class="leds leds-git-node" cx="8.75" cy="4.25" r="1.25" />
        <path class="leds leds-git-line" d="M3.25 4V8M3.25 7.25C3.25 5.6 8.75 6.4 8.75 5.5" />
      </svg>
    </button>

    <button
      type="button"
      class="control control-nav control-notif"
      class:active={notificationsOpen}
      class:tone-error={notificationTone === 'error'}
      class:tone-action={notificationTone === 'action'}
      class:tone-done={notificationTone === 'done'}
      aria-label={notificationCount > 0 ? `Notifications (${notificationCount})` : 'Notifications'}
      aria-pressed={notificationsOpen}
      title="Notifications"
      onclick={onToggleNotifications}
    >
      <svg viewBox="0 0 12 12" fill="none" aria-hidden="true">
        <path
          class="groove"
          d="M3.25 7.5V5.25C3.25 3.73 4.48 2.5 6 2.5C7.52 2.5 8.75 3.73 8.75 5.25V7.5L9.75 8.75H2.25L3.25 7.5Z"
        />
        <line class="groove" x1="5" y1="10.25" x2="7" y2="10.25" />
        <path
          class="leds leds-bell-body"
          d="M3.25 7.5V5.25C3.25 3.73 4.48 2.5 6 2.5C7.52 2.5 8.75 3.73 8.75 5.25V7.5L9.75 8.75H2.25L3.25 7.5Z"
        />
        <line class="leds leds-bell-clapper" x1="5" y1="10.25" x2="7" y2="10.25" />
      </svg>
      {#if notificationCount > 0}
        <span class="notif-badge" aria-hidden="true">
          {notificationCount > 9 ? '9+' : notificationCount}
        </span>
      {/if}
    </button>

    <button
      type="button"
      class="control control-nav"
      class:active={view === 'settings'}
      aria-label="Settings"
      aria-pressed={view === 'settings'}
      onclick={() => onNavigate('settings')}
    >
      <svg viewBox="0 0 12 12" fill="none" aria-hidden="true">
        <g class="groove">
          <circle cx="6" cy="6" r="3.45" />
          <line x1="6" y1="1.15" x2="6" y2="2.65" />
          <line x1="6" y1="9.35" x2="6" y2="10.85" />
          <line x1="1.15" y1="6" x2="2.65" y2="6" />
          <line x1="9.35" y1="6" x2="10.85" y2="6" />
          <line x1="2.57" y1="2.57" x2="3.63" y2="3.63" />
          <line x1="8.37" y1="8.37" x2="9.43" y2="9.43" />
          <line x1="9.43" y1="2.57" x2="8.37" y2="3.63" />
          <line x1="3.63" y1="8.37" x2="2.57" y2="9.43" />
        </g>
        <circle class="leds leds-cog-ring" cx="6" cy="6" r="3.45" />
        <line class="leds leds-cog-tooth" x1="6" y1="1.15" x2="6" y2="2.3" />
        <line class="leds leds-cog-tooth" x1="6" y1="9.7" x2="6" y2="10.85" />
        <line class="leds leds-cog-tooth" x1="1.15" y1="6" x2="2.3" y2="6" />
        <line class="leds leds-cog-tooth" x1="9.7" y1="6" x2="10.85" y2="6" />
        <line class="leds leds-cog-tooth" x1="2.57" y1="2.57" x2="3.38" y2="3.38" />
        <line class="leds leds-cog-tooth" x1="8.62" y1="8.62" x2="9.43" y2="9.43" />
        <line class="leds leds-cog-tooth" x1="9.43" y1="2.57" x2="8.62" y2="3.38" />
        <line class="leds leds-cog-tooth" x1="3.38" y1="8.62" x2="2.57" y2="9.43" />
      </svg>
    </button>
  </div>

  <!-- Stop double-click propagation so rapid button clicks never toggle maximize via the drag bar. -->
  <div class="controls" ondblclick={(e) => e.stopPropagation()}>
    <button
      type="button"
      class="control control-min"
      aria-label="Minimize window"
      onclick={() => void Window.Minimise()}
    >
      <svg viewBox="0 0 12 12" fill="none" aria-hidden="true">
        <line class="groove" x1="2" y1="6.5" x2="10" y2="6.5" />
        <line class="leds leds-min" x1="2" y1="6.5" x2="10" y2="6.5" />
      </svg>
    </button>

    <button
      type="button"
      class="control control-max"
      aria-label={isMaximised ? 'Restore window' : 'Maximize window'}
      onclick={toggleMaximise}
    >
      {#if isMaximised}
        <svg viewBox="0 0 12 12" fill="none" aria-hidden="true">
          <path class="groove" d="M4 3.5V2.25H9.75V8H8.5" />
          <rect class="groove" x="2.25" y="4" width="5.75" height="5.75" />
          <path class="leds leds-restore-back" d="M4 3.5V2.25H9.75V8H8.5" />
          <rect class="leds leds-restore-front" x="2.25" y="4" width="5.75" height="5.75" />
        </svg>
      {:else}
        <svg viewBox="0 0 12 12" fill="none" aria-hidden="true">
          <rect class="groove" x="2.25" y="2.25" width="7.5" height="7.5" />
          <rect class="leds leds-max" x="2.25" y="2.25" width="7.5" height="7.5" />
        </svg>
      {/if}
    </button>

    <button
      type="button"
      class="control control-close"
      aria-label="Close window"
      onclick={() => void Window.Close()}
    >
      <svg viewBox="0 0 12 12" fill="none" aria-hidden="true">
        <line class="groove" x1="2.5" y1="2.5" x2="9.5" y2="9.5" />
        <line class="groove" x1="9.5" y1="2.5" x2="2.5" y2="9.5" />
        <line class="leds leds-close" x1="2.5" y1="2.5" x2="9.5" y2="9.5" />
        <line class="leds leds-close" x1="9.5" y1="2.5" x2="2.5" y2="9.5" />
      </svg>
    </button>
  </div>
</header>

<style>
  .titlebar {
    height: 36px;
    flex: 0 0 auto;
    display: flex;
    align-items: center;
    justify-content: space-between;
    /* Keep buttons clear of Wails' 5px frameless edge-resize handles. */
    padding: 4px 10px 0 10px;
    background: var(--bg);
    user-select: none;
    --wails-draggable: drag;
  }

  .nav,
  .controls {
    display: flex;
    align-items: center;
    gap: 4px;
    --wails-draggable: no-drag;
  }

  .control {
    width: 34px;
    height: 28px;
    padding: 0;
    border: none;
    background: transparent;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    cursor: pointer;
    transition: transform 90ms ease;
  }

  .control svg {
    width: 12px;
    height: 12px;
    /* Let hover glow extend past the 12x12 viewBox without clipping. */
    overflow: visible;
  }

  /* Recessed laser-etched channel: dark top shadow + subtle lower bevel highlight. */
  .groove {
    stroke: #52525b;
    stroke-width: 1.5;
    stroke-linecap: round;
    stroke-linejoin: round;
    filter: drop-shadow(0 -1px 0 rgba(0, 0, 0, 0.95))
      drop-shadow(0 0.75px 0 rgba(255, 255, 255, 0.22));
    transition: stroke 180ms ease, opacity 180ms ease, filter 180ms ease;
  }

  /* Dotted LED overlay revealed on hover; each 0.01 dash renders as a round dot via linecap. */
  .leds {
    stroke-width: 1.55;
    stroke-linecap: round;
    stroke-linejoin: round;
    opacity: 0;
    transition: opacity 180ms ease, stroke 180ms ease, filter 180ms ease;
  }

  /* Open-path periods stay slightly under L/N so the terminal dot never clips past the endpoint. */
  .leds-sidebar-box {
    /* Closed rounded rect P ~= 33.14 -> 16 symmetric dots */
    stroke-dasharray: 0.01 2.06;
  }

  .leds-sidebar-rail {
    /* L = 8.0 -> 5 dots at 0..7.98 */
    stroke-dasharray: 0.01 1.985;
  }

  .leds-home-roof {
    /* L ~= 12.04 -> 7 symmetric dots including both eaves and peak */
    stroke-dasharray: 0.01 1.99;
  }

  .leds-home-body {
    /* L = 15.0 -> 8 dots along walls and floor */
    stroke-dasharray: 0.01 2.13;
  }

  .leds-grid {
    /* 3.5x3.5 closed rect P = 14.0 -> 8 dots aligned to corners */
    stroke-dasharray: 0.01 1.74;
  }

  .leds-col-l {
    /* L = 8.0 -> 5 dots at 0..7.98 */
    stroke-dasharray: 0.01 1.985;
  }

  .leds-col-m {
    /* L = 5.0 -> 3 dots at 0..4.98 */
    stroke-dasharray: 0.01 2.48;
  }

  .leds-col-r {
    /* L = 6.5 -> 4 dots at 0..6.48 */
    stroke-dasharray: 0.01 2.15;
  }

  .leds-git-node {
    /* Circle r = 1.25, P ~= 7.85 -> 4 symmetric dots */
    stroke-dasharray: 0.01 1.95;
  }

  .leds-git-line {
    stroke-dasharray: 0.01 1.95;
  }

  .leds-cog-ring {
    /* Closed circle r = 3.45, P ~= 21.68 -> 12 symmetric dots */
    stroke-dasharray: 0.01 1.796;
  }

  .leds-cog-tooth {
    /* Short tooth L ~= 1.15 -> single dot at outer tip */
    stroke-dasharray: 0.01 1.5;
  }

  .leds-bell-body {
    /* Bell silhouette perimeter -> symmetric dotted LEDs */
    stroke-dasharray: 0.01 1.92;
  }

  .leds-bell-clapper {
    /* L = 2.0 -> 2 dots */
    stroke-dasharray: 0.01 1.98;
  }

  .control-notif {
    position: relative;
  }

  .notif-badge {
    position: absolute;
    top: 2px;
    right: 2px;
    min-width: 13px;
    height: 13px;
    padding: 0 3px;
    border-radius: 999px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    font-size: 8px;
    font-weight: 700;
    line-height: 1;
    letter-spacing: 0;
    color: #09090b;
    background: #e4e4e7;
    box-shadow: 0 0 6px rgba(244, 244, 245, 0.75);
    pointer-events: none;
  }

  .control-notif.tone-error .notif-badge {
    background: #f87171;
    box-shadow: 0 0 7px rgba(248, 113, 113, 0.85);
  }

  .control-notif.tone-action .notif-badge {
    background: #fb923c;
    box-shadow: 0 0 7px rgba(251, 146, 60, 0.85);
  }

  .control-notif.tone-done .notif-badge {
    background: #4ade80;
    box-shadow: 0 0 7px rgba(74, 222, 128, 0.8);
  }

  .leds-min {
    /* L = 8.0 -> 5 dots at 0..7.98 */
    stroke-dasharray: 0.01 1.985;
  }

  .leds-max {
    /* Closed rect P = 30.0 -> 16 dots (4 steps/side, aligned to all 4 corners) */
    stroke-dasharray: 0.01 1.865;
  }

  .leds-restore-front {
    /* Closed rect P = 23.0 -> 12 dots (3 steps/side, aligned to all 4 corners) */
    stroke-dasharray: 0.01 1.9067;
  }

  .leds-restore-back {
    /* Open L-path L = 14.0 -> 8 dots at 0..13.965 */
    stroke-dasharray: 0.01 1.985;
  }

  .leds-close {
    /* Open diagonal L = 7*sqrt(2) ~= 9.8995 -> 5 dots at 0..9.88 (both tips + center) */
    stroke-dasharray: 0.01 2.46;
  }

  .control:active {
    transform: translateY(0.5px);
  }

  .control:focus-visible {
    outline: 1px solid rgba(255, 255, 255, 0.25);
    outline-offset: -2px;
    border-radius: 4px;
  }

  /* Nav & minimize: white-grey LED glow */
  .control-nav:is(:hover, :focus-visible, .active) .groove,
  .control-min:is(:hover, :focus-visible) .groove {
    stroke: #a1a1aa;
    opacity: 0.45;
    filter: drop-shadow(0 0 3px rgba(212, 212, 216, 0.4));
  }

  .control-nav:is(:hover, :focus-visible, .active) .leds,
  .control-min:is(:hover, :focus-visible) .leds {
    opacity: 1;
    stroke: #f4f4f5;
    filter: drop-shadow(0 0 2px rgba(244, 244, 245, 0.95))
      drop-shadow(0 0 7px rgba(212, 212, 216, 0.65));
  }

  /* Maximize / Restore: green LED glow */
  .control-max:is(:hover, :focus-visible) .groove {
    stroke: #22c55e;
    opacity: 0.4;
    filter: drop-shadow(0 0 3px rgba(34, 197, 94, 0.45));
  }

  .control-max:is(:hover, :focus-visible) .leds {
    opacity: 1;
    stroke: #86efac;
    filter: drop-shadow(0 0 2px rgba(134, 239, 172, 0.95))
      drop-shadow(0 0 8px rgba(34, 197, 94, 0.75));
  }

  /* Close: red LED glow */
  .control-close:is(:hover, :focus-visible) .groove {
    stroke: #ef4444;
    opacity: 0.4;
    filter: drop-shadow(0 0 3px rgba(239, 68, 68, 0.45));
  }

  .control-close:is(:hover, :focus-visible) .leds {
    opacity: 1;
    stroke: #fca5a5;
    filter: drop-shadow(0 0 2px rgba(252, 165, 165, 0.95))
      drop-shadow(0 0 8px rgba(239, 68, 68, 0.75));
  }
</style>
