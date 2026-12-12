import { findMentionTrigger, mentionCandidates } from './ticketMentions.ts';
import type { Ticket } from '../bindings/cardivore/internal/store/models.js';

const eq = (actual: unknown, expected: unknown, label: string): void => {
  const a = JSON.stringify(actual);
  const e = JSON.stringify(expected);
  if (a !== e) throw new Error(`${label}: expected ${e}, got ${a}`);
};

const mk = (
  id: string,
  title: string,
  status: string,
  createdAt: string,
  urgency = 'later',
  importance = 'valuable',
): Ticket =>
  ({
    id,
    projectId: 'p',
    parentId: null,
    title,
    status,
    importance,
    urgency,
    description: '',
    documentation: '',
    context: '',
    createdAt,
    updatedAt: createdAt,
    closedAt: '',
  }) as unknown as Ticket;

const list = [
  mk('a', 'Login page', 'todo', '2026-12-01T10:00:00Z', 'later', 'valuable'),
  mk('b', 'Fix login crash', 'done', '2026-12-02T10:00:00Z', 'asap', 'crucial'),
  mk('c', 'Billing export', 'in_progress', '2026-12-03T10:00:00Z', 'today', 'important'),
  mk('d', 'Dark mode', 'blocked', '2026-12-04T10:00:00Z', 'asap', 'important'),
  mk('e', 'Old idea', 'cancelled', '2026-12-05T10:00:00Z', 'asap', 'crucial'),
  mk('f', 'Search', 'todo', '2026-12-06T10:00:00Z', 'today', 'crucial'),
  mk('g', 'Settings', 'todo', '2026-12-07T10:00:00.5Z', 'asap', 'crucial'),
  mk('h', 'Onboarding', 'todo', '2026-12-07T10:00:00.25Z', 'this_week', 'crucial'),
];

const ids = (ts: Ticket[]): string[] => ts.map((t) => t.id);

eq(
  ids(mentionCandidates(list, '')),
  ['g', 'd', 'f', 'c', 'h'],
  'top five open tickets ordered by Kanban priority (urgency desc, importance desc)',
);
eq(ids(mentionCandidates(list, 'LOGIN')), ['a'], 'case-insensitive filter skips done');
eq(ids(mentionCandidates(list, 'old')), [], 'cancelled excluded');
eq(ids(mentionCandidates(list, '  ')), ['g', 'd', 'f', 'c', 'h'], 'blank query is empty');
eq(ids(mentionCandidates(list, 'zzz')), [], 'no match');

const tie = [
  mk('x', 'Later created', 'todo', '2026-12-02T10:00:00Z', 'today', 'crucial'),
  mk('y', 'Earlier created', 'todo', '2026-12-01T10:00:00Z', 'today', 'crucial'),
];
eq(ids(mentionCandidates(tie, '')), ['y', 'x'], 'equal urgency & importance breaks ties by older createdAt first');

eq(findMentionTrigger('@'), { atIndex: 0, query: '' }, 'bare at-sign');
eq(findMentionTrigger('hello @log'), { atIndex: 6, query: 'log' }, 'mid-text mention');
eq(findMentionTrigger('hello @fix login'), { atIndex: 6, query: 'fix login' }, 'multi-word query');
eq(findMentionTrigger('mail me@example'), null, 'e-mail does not trigger');
eq(findMentionTrigger('@ foo'), null, 'literal at-sign followed by space');
eq(findMentionTrigger('line\n@x'), { atIndex: 5, query: 'x' }, 'after newline');
eq(findMentionTrigger('@a\nb'), null, 'newline ends mention');
eq(findMentionTrigger('plain text'), null, 'no at-sign');
eq(findMentionTrigger('@' + 'x'.repeat(61)), null, 'overlong query');

console.log('ticketMentions tests passed');
