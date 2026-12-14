import { BOTTOM_SNAP_THRESHOLD_PX, resolveAutoStickOnScroll } from './chatScroll.ts';
import { quickScrollSpeed, quickScrollStep } from './quickScroll.ts';

const eq = (actual: unknown, expected: unknown, label: string): void => {
  if (actual !== expected) {
    throw new Error(`${label}: expected ${JSON.stringify(expected)}, got ${JSON.stringify(actual)}`);
  }
};

// 1. Stays pinned when already at the bottom.
{
  const res = resolveAutoStickOnScroll(
    { autoStick: true, jumpingToBottom: false, prevScrollTop: 2200 },
    { scrollTop: 2200, scrollHeight: 3000, clientHeight: 800 },
  );
  eq(res.autoStick, true, 'at bottom keeps autoStick true');
  eq(res.shouldSnapToBottom, false, 'at bottom does not need extra snap');
  eq(res.nextScrollTop, 2200, 'records current scrollTop');
}

// 2. Content height grows while autoStick is true (e.g. tall SQL blocks, images, reflow):
//    scrollTop did NOT move upward, so autoStick must NOT detach and must snap to bottom!
{
  const res = resolveAutoStickOnScroll(
    { autoStick: true, jumpingToBottom: false, prevScrollTop: 2200 },
    { scrollTop: 2200, scrollHeight: 6400, clientHeight: 800 },
  );
  eq(res.autoStick, true, 'layout growth must not detach autoStick');
  eq(res.shouldSnapToBottom, true, 'layout growth triggers snap to bottom');
  eq(res.nextScrollTop, 2200, 'tracks scrollTop');
}

// 3. Programmatic scroll event arrives slightly after scrollHeight grew (scrollTop moved down, not up).
{
  const res = resolveAutoStickOnScroll(
    { autoStick: true, jumpingToBottom: false, prevScrollTop: 1500 },
    { scrollTop: 2200, scrollHeight: 5000, clientHeight: 800 },
  );
  eq(res.autoStick, true, 'downward scroll during growth keeps autoStick true');
  eq(res.shouldSnapToBottom, true, 'snaps to newly expanded bottom');
}

// 4. Viewport shrinks (e.g. FindBar opens or multi-line composer expands) while pinned.
{
  const res = resolveAutoStickOnScroll(
    { autoStick: true, jumpingToBottom: false, prevScrollTop: 2200 },
    { scrollTop: 2200, scrollHeight: 3000, clientHeight: 650 },
  );
  eq(res.autoStick, true, 'clientHeight shrink does not detach autoStick');
  eq(res.shouldSnapToBottom, true, 'snaps back to bottom after clientHeight shrink');
}

// 5. User scrolls upward past threshold -> detaches autoStick cleanly.
{
  const res = resolveAutoStickOnScroll(
    { autoStick: true, jumpingToBottom: false, prevScrollTop: 2200 },
    { scrollTop: 2100, scrollHeight: 3000, clientHeight: 800 },
  );
  eq(res.autoStick, false, 'upward scroll past threshold detaches autoStick');
  eq(res.shouldSnapToBottom, false, 'must not yank user back to bottom');
  eq(res.nextScrollTop, 2100, 'updates tracked scrollTop');
}

// 6. User nudges up slightly within threshold, then scrolls further up past threshold.
{
  const step1 = resolveAutoStickOnScroll(
    { autoStick: true, jumpingToBottom: false, prevScrollTop: 2200 },
    { scrollTop: 2180, scrollHeight: 3000, clientHeight: 800 },
  );
  eq(step1.autoStick, true, 'within threshold stays pinned');
  eq(step1.nextScrollTop, 2180, 'updates prevScrollTop on tiny nudge');

  const step2 = resolveAutoStickOnScroll(
    { autoStick: step1.autoStick, jumpingToBottom: false, prevScrollTop: step1.nextScrollTop },
    { scrollTop: 2140, scrollHeight: 3000, clientHeight: 800 },
  );
  eq(step2.autoStick, false, 'second upward step crosses threshold and detaches');
  eq(step2.shouldSnapToBottom, false, 'no snap after detach');
}

// 7. Detached user scrolls downward partway -> stays detached until within threshold.
{
  const mid = resolveAutoStickOnScroll(
    { autoStick: false, jumpingToBottom: false, prevScrollTop: 1000 },
    { scrollTop: 1800, scrollHeight: 3000, clientHeight: 800 },
  );
  eq(mid.autoStick, false, 'partial scroll down stays detached');
  eq(mid.shouldSnapToBottom, false, 'does not snap early');

  const arrived = resolveAutoStickOnScroll(
    { autoStick: mid.autoStick, jumpingToBottom: false, prevScrollTop: mid.nextScrollTop },
    { scrollTop: 3000 - 800 - (BOTTOM_SNAP_THRESHOLD_PX - 1), scrollHeight: 3000, clientHeight: 800 },
  );
  eq(arrived.autoStick, true, 're-attaches once within bottom threshold');
}

// 8. Smooth jump-to-bottom ignores intermediate frames and clears flag upon arrival.
{
  const mid = resolveAutoStickOnScroll(
    { autoStick: true, jumpingToBottom: true, prevScrollTop: 400 },
    { scrollTop: 1200, scrollHeight: 3000, clientHeight: 800 },
  );
  eq(mid.autoStick, true, 'keeps autoStick true during smooth jump');
  eq(mid.jumpingToBottom, true, 'keeps jumpingToBottom true mid-flight');
  eq(mid.shouldSnapToBottom, false, 'does not interrupt smooth animation');

  const done = resolveAutoStickOnScroll(
    { autoStick: mid.autoStick, jumpingToBottom: mid.jumpingToBottom, prevScrollTop: mid.nextScrollTop },
    { scrollTop: 2190, scrollHeight: 3000, clientHeight: 800 },
  );
  eq(done.autoStick, true, 'pinned after arriving');
  eq(done.jumpingToBottom, false, 'clears jumpingToBottom upon arrival');
}

// Slow middle-click scrolling must cross the snap threshold even at high refresh rates.
{
  eq(quickScrollSpeed(-7), 0, 'small pointer jitter is ignored');
  eq(quickScrollSpeed(-80), -quickScrollSpeed(80), 'speed is symmetric');
  eq(quickScrollSpeed(80) > quickScrollSpeed(20), true, 'speed increases with distance');
  eq(quickScrollSpeed(800), quickScrollSpeed(1600), 'speed is capped');
  let pending = 0;
  let top = 2200;
  let autoStick = true;
  for (let frame = 0; frame < 144; frame++) {
    pending += quickScrollSpeed(-20) / 144;
    const step = quickScrollStep(pending);
    if (!step) continue;
    pending -= step;
    const next = resolveAutoStickOnScroll(
      { autoStick, jumpingToBottom: false, prevScrollTop: top },
      { scrollTop: top + step, scrollHeight: 3000, clientHeight: 800 },
    );
    eq(next.shouldSnapToBottom, false, 'quick scroll never fights auto-stick');
    autoStick = next.autoStick;
    top = next.nextScrollTop;
  }
  eq(autoStick, false, 'slow quick scroll detaches from the bottom');
  eq(Math.abs(top - 2200 - quickScrollSpeed(-20)) < 2, true, 'fractional movement is retained');
}

console.log('chatScroll tests passed');
