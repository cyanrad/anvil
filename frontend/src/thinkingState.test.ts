import type { ChatMessagePart } from './chatTimeline.ts';
import {
  isThinkingOpen,
  isThinkingPartActive,
  thinkingPartKey,
  toggleThinkingOpen,
} from './thinkingState.ts';

const eq = (actual: unknown, expected: unknown, label: string): void => {
  if (actual !== expected) {
    throw new Error(`${label}: expected ${JSON.stringify(expected)}, got ${JSON.stringify(actual)}`);
  }
};

// 1. Auto-opens only while thinking is the model's current activity, then auto-collapses when it moves on or finishes.
{
  let overrides: Record<string, boolean> = {};

  const thinkingOnly: ChatMessagePart[] = [
    { id: 'p1', kind: 'thinking', text: 'Inspecting files...' },
  ];
  eq(isThinkingPartActive(true, thinkingOnly, 0), true, 'thinking is active when last visible part while streaming');
  eq(isThinkingOpen(overrides, 'm1', 'p1', true), true, 'active thinking auto-opens');

  // Model starts a tool call -> p1 is no longer the current activity -> auto-collapses.
  const afterTool: ChatMessagePart[] = [
    ...thinkingOnly,
    {
      id: 'tool-1',
      kind: 'tool',
      tool: { stepIndex: 1, name: 'Bash', summary: 'git status', output: '', status: 'running' },
    },
  ];
  eq(isThinkingPartActive(true, afterTool, 0), false, 'thinking no longer active once tool starts');
  eq(isThinkingOpen(overrides, 'm1', 'p1', false), false, 'finished thinking auto-collapses when tool starts');

  // Model starts a second thinking block -> p2 is active (auto-open), p1 stays collapsed.
  const secondThinking: ChatMessagePart[] = [
    ...afterTool,
    { id: 'p2', kind: 'thinking', text: 'Planning next edit...' },
  ];
  eq(isThinkingPartActive(true, secondThinking, 0), false, 'earlier thinking remains inactive');
  eq(isThinkingPartActive(true, secondThinking, 2), true, 'latest thinking is active');
  eq(isThinkingOpen(overrides, 'm1', 'p1', false), false, 'earlier thinking stays collapsed');
  eq(isThinkingOpen(overrides, 'm1', 'p2', true), true, 'latest thinking auto-opens');

  // Stream finishes (even if last part was thinking) -> auto-collapses.
  eq(isThinkingPartActive(false, secondThinking, 2), false, 'thinking inactive once streaming ends');
  eq(isThinkingOpen(overrides, 'm1', 'p2', false), false, 'thinking auto-collapses when streaming ends');

  // User goes up and opens p1 manually -> stays open across new commands and stream completion until collapsed again.
  overrides = toggleThinkingOpen(overrides, thinkingPartKey('m1', 'p1'), false);
  eq(isThinkingOpen(overrides, 'm1', 'p1', false), true, 'manually opened thinking stays open');

  // Even if another tool or text part arrives later, p1 stays open.
  eq(isThinkingOpen(overrides, 'm1', 'p1', false), true, 'manually opened thinking remains open on updates');

  // User manually collapses p1 -> closes and stays closed.
  overrides = toggleThinkingOpen(overrides, thinkingPartKey('m1', 'p1'), true);
  eq(isThinkingOpen(overrides, 'm1', 'p1', false), false, 'manually collapsed thinking closes');
}

// 2. User manually collapsing an active live thinking block keeps it collapsed.
{
  let overrides: Record<string, boolean> = {};
  eq(isThinkingOpen(overrides, 'm2', 'p1', true), true, 'live thinking starts open');

  overrides = toggleThinkingOpen(overrides, thinkingPartKey('m2', 'p1'), true);
  eq(isThinkingOpen(overrides, 'm2', 'p1', true), false, 'manually collapsed live thinking stays closed');
  eq(isThinkingOpen(overrides, 'm2', 'p1', false), false, 'stays closed after thinking finishes too');
}

console.log('thinkingState tests passed');
