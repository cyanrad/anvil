import {
  canGoBack,
  canGoForward,
  createPageHistory,
  prunePageHistory,
  pushPageHistory,
  stepPageHistory,
} from './pageHistory.ts';

const eq = (actual: unknown, expected: unknown, label: string): void => {
  const a = JSON.stringify(actual);
  const e = JSON.stringify(expected);
  if (a !== e) throw new Error(`${label}: expected ${e}, got ${a}`);
};

// 1. Basic push, back, forward, and branch truncation.
{
  let h = createPageHistory('home');
  eq(canGoBack(h), false, 'initial cannot go back');
  eq(canGoForward(h), false, 'initial cannot go forward');

  h = pushPageHistory(h, 'arch');
  h = pushPageHistory(h, 'arch'); // duplicate ignored
  h = pushPageHistory(h, 'mcp');
  eq(h.entries, ['home', 'arch', 'mcp'], 'entries recorded without consecutive duplicates');
  eq(canGoBack(h), true, 'can go back');
  eq(canGoForward(h), false, 'at tip cannot go forward');

  let step = stepPageHistory(h, 'back');
  h = step.history;
  eq(step.pageId, 'arch', 'back to arch');
  eq(canGoBack(h), true, 'can still go back to home');
  eq(canGoForward(h), true, 'can go forward to mcp');

  step = stepPageHistory(h, 'back');
  h = step.history;
  eq(step.pageId, 'home', 'back to home');
  eq(canGoBack(h), false, 'at start cannot go back');

  step = stepPageHistory(h, 'forward');
  h = step.history;
  eq(step.pageId, 'arch', 'forward to arch');

  // Navigating to a new page truncates old forward branch ('mcp').
  h = pushPageHistory(h, 'ui');
  eq(h.entries, ['home', 'arch', 'ui'], 'forward branch truncated on new navigation');
  eq(canGoForward(h), false, 'no forward after new branch');
}

// 2. Skips deleted pages and prunes cleanly.
{
  let h = createPageHistory('p1');
  h = pushPageHistory(h, 'p2');
  h = pushPageHistory(h, 'p3');

  const valid = new Set(['p1', 'p3']);
  const stepped = stepPageHistory(h, 'back', valid);
  eq(stepped.pageId, 'p1', 'back skips deleted page p2');

  const pruned = prunePageHistory(h, 'p2');
  eq(pruned.entries, ['p1', 'p3'], 'pruned removes deleted page');
  eq(pruned.index, 1, 'index stays on p3');
}

console.log('pageHistory tests passed');
