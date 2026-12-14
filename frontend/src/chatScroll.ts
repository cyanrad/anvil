export const BOTTOM_SNAP_THRESHOLD_PX = 40;

export interface ScrollMetrics {
  scrollTop: number;
  scrollHeight: number;
  clientHeight: number;
}

export interface AutoStickState {
  autoStick: boolean;
  jumpingToBottom: boolean;
  prevScrollTop: number;
}

export interface AutoStickResult {
  autoStick: boolean;
  jumpingToBottom: boolean;
  shouldSnapToBottom: boolean;
  nextScrollTop: number;
}

/**
 * Pure scroll-state transition for ChatFeed.
 *
 * Key invariant: while `autoStick` is true, layout/content growth (images loading, markdown
 * reflow, tab unhiding, or programmatic scroll events arriving after scrollHeight expands)
 * must NEVER detach `autoStick` — only an actual upward scroll (`scrollTop < prevScrollTop - 1`)
 * away from the bottom detaches it.
 */
export function resolveAutoStickOnScroll(
  state: AutoStickState,
  metrics: ScrollMetrics,
  thresholdPx = BOTTOM_SNAP_THRESHOLD_PX,
): AutoStickResult {
  const { scrollTop, scrollHeight, clientHeight } = metrics;
  const distFromBottom = scrollHeight - scrollTop - clientHeight;
  const atBottom = distFromBottom < thresholdPx;

  // Ignore intermediate frames of the smooth jump-to-bottom animation.
  if (state.jumpingToBottom) {
    return {
      autoStick: true,
      jumpingToBottom: !atBottom,
      shouldSnapToBottom: false,
      nextScrollTop: scrollTop,
    };
  }

  if (atBottom) {
    return {
      autoStick: true,
      jumpingToBottom: false,
      shouldSnapToBottom: false,
      nextScrollTop: scrollTop,
    };
  }

  if (state.autoStick) {
    // Only detach when scrollTop genuinely moved upward (user scrolled up).
    // If scrollTop stayed put or moved down while scrollHeight grew underneath, stay pinned!
    const scrolledUp = scrollTop < state.prevScrollTop - 1;
    if (!scrolledUp) {
      return {
        autoStick: true,
        jumpingToBottom: false,
        shouldSnapToBottom: true,
        nextScrollTop: scrollTop,
      };
    }
    return {
      autoStick: false,
      jumpingToBottom: false,
      shouldSnapToBottom: false,
      nextScrollTop: scrollTop,
    };
  }

  return {
    autoStick: false,
    jumpingToBottom: false,
    shouldSnapToBottom: false,
    nextScrollTop: scrollTop,
  };
}
