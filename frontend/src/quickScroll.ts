// The window never scrolls. For gutters and headers, consider only the main
// panes, not every code block or tool result in a long conversation.
const panes = [
  '.messages', '.board', '.col-cards', '.panel-body', '.cm-scroller', '.page-list',
  '.side-rail', '.main-pane', '.actions-page', '.diff-scroll', '.commit-list',
  '.dtv-scroll', '.dtv-raw', '.qs-list', '.form', '.branch-list', '.wt-list',
  '.dirty-list', '.context-panel textarea', '.prompt-editor',
].join(',');

const overlays = 'dialog[open], [role="dialog"], [role="alertdialog"], .history-panel.open, .notif-panel.open';

function scrollAxes(el: HTMLElement) {
  const style = getComputedStyle(el);
  return {
    x: /auto|scroll/.test(style.overflowX) && el.scrollWidth > el.clientWidth,
    y: /auto|scroll/.test(style.overflowY) && el.scrollHeight > el.clientHeight,
  };
}

function scrollTargets(target: Element, x: number, y: number) {
  const scope = target.closest(overlays) ??
    Array.from(document.querySelectorAll(overlays)).find(el => el.getClientRects().length) ??
    document.body;
  let horizontal: HTMLElement | undefined;
  let vertical: HTMLElement | undefined;

  // A wide code block inside a conversation can scroll on a different axis
  // from its parent. Lock both targets at the start of the gesture.
  for (let el: Element | null = target; el && scope.contains(el); el = el.parentElement) {
    if (!(el instanceof HTMLElement)) continue;
    const axes = scrollAxes(el);
    if (axes.x) horizontal ??= el;
    if (axes.y) vertical ??= el;
    if (vertical && horizontal) break;
  }
  if (vertical) return { horizontal, vertical };

  let nearest = Infinity;
  let nearestX = horizontal ? 0 : Infinity;
  for (const pane of scope.querySelectorAll<HTMLElement>(panes)) {
    if (!pane.clientHeight || !pane.clientWidth || pane.closest('[aria-hidden="true"]')) continue;
    const rect = pane.getBoundingClientRect();
    if (rect.right <= 0 || rect.left >= innerWidth || rect.bottom <= 0 || rect.top >= innerHeight) continue;
    const axes = scrollAxes(pane);
    const distance = Math.hypot(
      Math.max(rect.left - x, 0, x - rect.right),
      Math.max(rect.top - y, 0, y - rect.bottom),
    );
    if (axes.y && distance < nearest) {
      nearest = distance;
      vertical = pane;
    }
    if (axes.x && distance < nearestX) {
      nearestX = distance;
      horizontal = pane;
    }
  }
  // Never pan an unrelated pane when starting from a gutter.
  if (vertical && horizontal && !horizontal.contains(vertical) && !vertical.contains(horizontal)) {
    if (nearestX < nearest) vertical = undefined;
    else horizontal = undefined;
  }
  return { horizontal, vertical };
}

const deadZone = 8;

// CSS pixels per second, capped for long movements.
export function quickScrollSpeed(offset: number): number {
  const distance = Math.max(0, Math.abs(offset) - deadZone);
  return Math.sign(offset) * Math.min(4800, distance * (4 + distance / 20));
}

// Batch slow movement so it survives pixel rounding and ChatFeed's 1px tolerance.
export function quickScrollStep(accumulated: number): number {
  return Math.abs(accumulated) < 2 ? 0 : Math.trunc(accumulated);
}

let stopActive: (() => void) | undefined;

function handleMouseDown(event: MouseEvent): void {
  if (stopActive) {
    event.preventDefault();
    event.stopImmediatePropagation();
    stopActive();
    return;
  }
  if (event.button !== 1 || !(event.target instanceof Element)) return;
  if (event.target.closest('.titlebar, a[href]')) return;
  const { clientX: x, clientY: y } = event;
  const { horizontal, vertical } = scrollTargets(event.target, x, y);
  if (!horizontal && !vertical) return;
  event.preventDefault();
  event.stopImmediatePropagation();

  const layer = document.createElement('div');
  layer.className = 'quick-scroll';
  layer.setAttribute('aria-hidden', 'true');
  layer.style.setProperty('--origin-x', `${x}px`);
  layer.style.setProperty('--origin-y', `${y}px`);
  layer.dataset.axes = horizontal && vertical ? 'both' : horizontal ? 'x' : 'y';
  document.body.append(layer);
  vertical?.dispatchEvent(new Event('quickscrollstart'));

  const controller = new AbortController();
  const options = { capture: true, signal: controller.signal };
  let frame = 0;
  let previous = performance.now();
  let vx = 0, vy = 0, dx = 0, dy = 0;
  let dragged = false;

  const stop = () => {
    stopActive = undefined;
    controller.abort();
    cancelAnimationFrame(frame);
    layer.remove();
  };
  stopActive = stop;
  const animate = (now: number) => {
    if ((vertical && !vertical.clientHeight) || (horizontal && !horizontal.clientWidth)) {
      stop();
      return;
    }
    const seconds = Math.min(50, Math.max(0, now - previous)) / 1000;
    previous = now;
    dx += vx * seconds;
    dy += vy * seconds;
    const left = quickScrollStep(dx);
    const top = quickScrollStep(dy);
    if (left && horizontal) horizontal.scrollLeft += left;
    if (top && vertical) vertical.scrollTop += top;
    dx -= left;
    dy -= top;
    frame = requestAnimationFrame(animate);
  };

  window.addEventListener('mousemove', e => {
    vx = horizontal ? quickScrollSpeed(e.clientX - x) : 0;
    vy = vertical ? quickScrollSpeed(e.clientY - y) : 0;
    if (vx || vy) dragged = true;
  }, options);
  window.addEventListener('mouseup', e => {
    // A stationary click latches; a held drag stops on release.
    if (e.button === 1 && dragged) stop();
  }, options);
  window.addEventListener('keydown', e => {
    if (e.key === 'Escape') {
      e.preventDefault();
      e.stopImmediatePropagation();
    }
    stop();
  }, options);
  window.addEventListener('wheel', stop, { ...options, passive: true });
  window.addEventListener('blur', stop, { signal: controller.signal });
  document.addEventListener('visibilitychange', stop, options);
  frame = requestAnimationFrame(animate);
}

export function installQuickScroll(): void {
  window.addEventListener('mousedown', handleMouseDown, true);
}
