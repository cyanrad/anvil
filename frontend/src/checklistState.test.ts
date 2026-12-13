import type { ChatMessagePart } from './chatTimeline.ts';
import {
  checklistPartKey,
  checklistProgress,
  getActiveChecklistItem,
  isChecklistOpen,
  partitionChecklistParts,
  toggleChecklistOpen,
} from './checklistState.ts';
import { groupDisplayParts } from './toolGroups.ts';

const eq = (actual: unknown, expected: unknown, label: string): void => {
  const a = JSON.stringify(actual);
  const b = JSON.stringify(expected);
  if (a !== b) {
    throw new Error(`${label}: expected ${b}, got ${a}`);
  }
};

// 1. Partitions checklist parts out of bodyParts so checklist renders at bottom
//    and does not split contiguous tool runs.
{
  const parts: ChatMessagePart[] = [
    { id: 't1', kind: 'tool', tool: { stepIndex: 1, name: 'Read', summary: 'a.ts', output: '', status: 'done' } },
    {
      id: 'checklist',
      kind: 'checklist',
      checklist: {
        items: [
          { id: '1', text: 'Inspect', status: 'completed' },
          { id: '2', text: 'Edit', status: 'in_progress', activeForm: 'Editing files' },
        ],
      },
    },
    { id: 't2', kind: 'tool', tool: { stepIndex: 2, name: 'Read', summary: 'b.ts', output: '', status: 'done' } },
    { id: 'p1', kind: 'text', text: 'Updated files.' },
  ];

  const { bodyParts, checklistParts } = partitionChecklistParts(parts);
  eq(bodyParts.map((p) => p.id), ['t1', 't2', 'p1'], 'bodyParts preserves order without checklist');
  eq(checklistParts.map((p) => p.id), ['checklist'], 'checklistParts extracts checklist');

  // Consecutive reads that previously straddled the checklist now group together cleanly.
  const grouped = groupDisplayParts(bodyParts, false);
  eq(grouped.length, 2, 'merged 2 reads + trailing text');
  eq(grouped[0].kind, 'tool_group', 'reads merged into one tool group');
  if (grouped[0].kind === 'tool_group') {
    eq(grouped[0].count, 2, 'both reads combined');
  }
}

// 2. Auto-open while streaming, auto-collapse when turn finishes, and manual overrides.
{
  let overrides: Record<string, boolean> = {};
  const key = checklistPartKey('m1', 'checklist');

  // Live streaming starts expanded.
  eq(isChecklistOpen(overrides, 'm1', 'checklist', true), true, 'open while streaming');

  // Turn finishes -> auto-collapses into compact bar.
  eq(isChecklistOpen(overrides, 'm1', 'checklist', false), false, 'auto-collapses when finished');

  // User clicks compact bar after turn finishes -> expands.
  overrides = toggleChecklistOpen(overrides, key, false, false);
  eq(isChecklistOpen(overrides, 'm1', 'checklist', false), true, 'manual expand after turn finishes');

  // User clicks again -> collapses and clears override.
  overrides = toggleChecklistOpen(overrides, key, true, false);
  eq(isChecklistOpen(overrides, 'm1', 'checklist', false), false, 'manual collapse after expanding');
  eq(key in overrides, false, 'override removed when matching default');
}

// 3. Manual collapse during streaming persists across completion; re-expanding restores auto-collapse.
{
  let overrides: Record<string, boolean> = {};
  const key = checklistPartKey('m2', 'checklist');

  // Collapse mid-stream.
  overrides = toggleChecklistOpen(overrides, key, true, true);
  eq(isChecklistOpen(overrides, 'm2', 'checklist', true), false, 'manually collapsed mid-stream');
  eq(isChecklistOpen(overrides, 'm2', 'checklist', false), false, 'stays collapsed after turn ends');

  // Re-expand mid-stream -> returns to default, so it still auto-collapses on finish.
  overrides = toggleChecklistOpen(overrides, key, false, true);
  eq(isChecklistOpen(overrides, 'm2', 'checklist', true), true, 're-expanded mid-stream');
  eq(key in overrides, false, 'override cleared when re-expanded to match streaming default');
  eq(isChecklistOpen(overrides, 'm2', 'checklist', false), false, 'auto-collapses when turn finishes');
}

// 4. Progress & active step helpers.
{
  const items = [
    { id: '1', text: 'One', status: 'completed' as const },
    { id: '2', text: 'Two', status: 'in_progress' as const, activeForm: 'Doing two' },
    { id: '3', text: 'Three', status: 'cancelled' as const },
    { id: '4', text: 'Four', status: 'pending' as const },
  ];
  eq(checklistProgress(items), { done: 1, total: 3, pct: 33 }, 'progress excludes cancelled items');
  eq(getActiveChecklistItem(items)?.activeForm, 'Doing two', 'finds active in_progress item');
  eq(
    getActiveChecklistItem([{ id: '1', text: 'Done', status: 'completed' }]),
    undefined,
    'no active item when all completed',
  );
}

console.log('checklistState tests passed');
