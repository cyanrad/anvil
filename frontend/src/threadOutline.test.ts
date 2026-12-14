import {
  applyMessageSummary,
  buildThreadOutline,
  clampSummary,
  deriveFallbackSummary,
  findActiveOutlineId,
  needsOutlineBackfill,
  type OutlineSourceMessage,
} from './threadOutline.ts';

const ok = (cond: boolean, label: string): void => {
  if (!cond) throw new Error(`Assertion failed: ${label}`);
};

const eq = (actual: unknown, expected: unknown, label: string): void => {
  if (actual !== expected) {
    throw new Error(`Assertion failed (${label}): expected ${JSON.stringify(expected)}, got ${JSON.stringify(actual)}`);
  }
};

// 1. Threshold: fewer than 5 messages returns empty outline and skips backfill.
{
  const shortThread: OutlineSourceMessage[] = [
    { id: 'u1', role: 'user', text: 'First prompt' },
    { id: 'a1', role: 'assistant', text: 'Reply 1' },
    { id: 'u2', role: 'user', text: 'Second prompt' },
    { id: 'a2', role: 'assistant', text: 'Reply 2' },
  ];
  eq(buildThreadOutline(shortThread).length, 0, 'under 5 messages hides outline');
  eq(needsOutlineBackfill(shortThread), false, 'under 5 messages skips backfill');
}

// 2. 5+ messages produces user-turn outline preferring titling-bot summaries with clean fallback.
{
  const longThread: OutlineSourceMessage[] = [
    { id: 'u1', role: 'user', text: 'Add CSV table viewer with sorting', summary: 'CSV table viewer' },
    { id: 'a1', role: 'assistant', text: 'Done' },
    { id: 'u2', role: 'user', text: '@"Fix edit buttons" remove the line above them' },
    { id: 'a2', role: 'assistant', text: 'Done' },
    { id: 'u3', role: 'user', text: '', attachments: [{ name: 'screenshot.png' }] },
  ];
  const items = buildThreadOutline(longThread);
  eq(items.length, 3, 'creates 3 user-turn outline bullets for 5-message thread');
  eq(items[0].summary, 'CSV table viewer', 'uses persisted summary when present');
  eq(items[0].hasGeneratedSummary, true, 'marks persisted summary');
  eq(items[1].hasGeneratedSummary, false, 'marks fallback summary');
  ok(items[1].summary.startsWith('Fix edit buttons'), 'unwraps ticket mention in fallback');
  ok(Array.from(items[1].summary).length <= 25, 'clamps fallback summary to 25 chars');
  eq(items[2].summary, 'screenshot.png', 'uses attachment name fallback for image-only turn');
  eq(needsOutlineBackfill(longThread), true, 'detects missing summaries');

  // Applying summaries resolves backfill need.
  let updated = applyMessageSummary(longThread, 'u2', 'Fix edit button styles');
  updated = applyMessageSummary(updated, 'u3', 'Inspect screenshot');
  eq(needsOutlineBackfill(updated), false, 'backfill no longer needed once all user turns summarized');
  eq(buildThreadOutline(updated)[1].summary, 'Fix edit button styles', 'applied summary appears in outline');
}

// 3. Scroll-spy active selection.
{
  eq(findActiveOutlineId([]), null, 'empty positions returns null');
  eq(
    findActiveOutlineId([
      { id: 'u1', top: -420 },
      { id: 'u2', top: -40 },
      { id: 'u3', top: 310 },
    ]),
    'u2',
    'selects last user message at or above anchor offset',
  );
  eq(
    findActiveOutlineId([
      { id: 'u1', top: 120 },
      { id: 'u2', top: 480 },
    ]),
    'u1',
    'defaults to first item when scrolled above all items',
  );
  eq(
    findActiveOutlineId(
      [
        { id: 'u1', top: -420 },
        { id: 'u2', top: 20 },
        { id: 'u3', top: 310 },
      ],
      72,
      true,
    ),
    'u3',
    'selects latest item when scrolled to the bottom even if its top is below anchorOffset',
  );
}

// 4. Clamp helper handles Unicode code points cleanly and fallback breaks on word boundaries.
{
  eq(clampSummary('  hello   world  '), 'hello world', 'normalizes whitespace');
  eq(deriveFallbackSummary('   '), 'Message', 'empty fallback');
  eq(
    deriveFallbackSummary('Verify scroll spy highlighting and narrow viewport docking'),
    'Verify scroll spy…',
    'truncates long fallback at a word boundary with ellipsis',
  );
}

console.log('threadOutline tests passed');
