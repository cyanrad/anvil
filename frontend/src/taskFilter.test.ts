import type {
  Ticket,
  TicketImportance,
  TicketStatus,
  TicketUrgency,
} from '../bindings/cardivore/internal/store/models.js';
import {
  TASK_FILTER_STORAGE_KEY,
  activeFilterCount,
  createEmptyTaskFilter,
  deserializeTaskFilter,
  filterTickets,
  hasActiveTaskFilter,
  loadTaskFilter,
  pruneProjectFilter,
  saveTaskFilter,
  serializeTaskFilter,
} from './taskFilter.ts';

const eq = (actual: unknown, expected: unknown, label: string): void => {
  const a = JSON.stringify(actual);
  const e = JSON.stringify(expected);
  if (a !== e) throw new Error(`${label}: expected ${e}, got ${a}`);
};

const mkTicket = (overrides: Partial<Ticket> & { id: string }): Ticket => ({
  projectId: 'p1',
  parentId: null,
  title: overrides.id,
  status: 'todo' as TicketStatus,
  importance: 'valuable' as TicketImportance,
  urgency: 'later' as TicketUrgency,
  description: '',
  documentation: '',
  context: '',
  createdAt: '2026-12-09T10:00:00Z',
  updatedAt: '2026-12-09T10:00:00Z',
  closedAt: '',
  ...overrides,
});

const now = Date.parse('2026-12-09T15:00:00Z');
const tickets: Ticket[] = [
  mkTicket({
    id: 't1',
    projectId: 'p1',
    title: 'Kanban Ticket Sorting',
    importance: 'crucial' as TicketImportance,
    urgency: 'asap' as TicketUrgency,
    createdAt: '2026-12-09T12:00:00Z',
    updatedAt: '2026-12-09T14:30:00Z',
  }),
  mkTicket({
    id: 't2',
    projectId: 'p2',
    title: 'Fix Chat History Clicks',
    importance: 'important' as TicketImportance,
    urgency: 'today' as TicketUrgency,
    createdAt: '2026-12-05T10:00:00Z',
    updatedAt: '2026-12-08T18:00:00Z',
  }),
  mkTicket({
    id: 't3',
    projectId: 'p3',
    title: 'Refactor Storage Layer',
    importance: 'valuable' as TicketImportance,
    urgency: 'later' as TicketUrgency,
    createdAt: '2026-10-15T09:00:00Z',
    updatedAt: '2026-11-20T09:00:00Z',
  }),
];

// Empty filter returns all tickets untouched.
const empty = createEmptyTaskFilter();
eq(hasActiveTaskFilter(empty), false, 'empty filter inactive');
eq(activeFilterCount(empty), 0, 'empty filter count 0');
eq(filterTickets(tickets, empty, now).map((t) => t.id), ['t1', 't2', 't3'], 'empty filter returns all');

// Title filter (case-insensitive substring).
eq(
  filterTickets(tickets, { ...empty, title: '  chat ' }, now).map((t) => t.id),
  ['t2'],
  'title filter matches substring case-insensitively',
);

// Importance multi-select.
eq(
  filterTickets(tickets, {
    ...empty,
    importances: ['crucial' as TicketImportance, 'valuable' as TicketImportance],
  }, now).map((t) => t.id),
  ['t1', 't3'],
  'importance multi-select',
);

// Urgency multi-select.
eq(
  filterTickets(tickets, {
    ...empty,
    urgencies: ['asap' as TicketUrgency, 'today' as TicketUrgency],
  }, now).map((t) => t.id),
  ['t1', 't2'],
  'urgency multi-select',
);

// Created at presets (24h, 7d, 30d).
eq(
  filterTickets(tickets, { ...empty, created: { preset: '24h', from: '', to: '' } }, now).map((t) => t.id),
  ['t1'],
  'created 24h',
);
eq(
  filterTickets(tickets, { ...empty, created: { preset: '7d', from: '', to: '' } }, now).map((t) => t.id),
  ['t1', 't2'],
  'created 7d',
);

// Updated at presets (24h, 30d).
eq(
  filterTickets(tickets, { ...empty, updated: { preset: '24h', from: '', to: '' } }, now).map((t) => t.id),
  ['t1', 't2'],
  'updated 24h',
);
eq(
  filterTickets(tickets, { ...empty, updated: { preset: '30d', from: '', to: '' } }, now).map((t) => t.id),
  ['t1', 't2', 't3'],
  'updated 30d',
);

// Custom local date range for created and updated.
eq(
  filterTickets(
    tickets,
    { ...empty, created: { preset: 'custom', from: '2026-12-01', to: '2026-12-06' } },
    now,
  ).map((t) => t.id),
  ['t2'],
  'created custom range',
);
eq(
  filterTickets(
    tickets,
    { ...empty, updated: { preset: 'custom', from: '2026-11-01', to: '2026-11-30' } },
    now,
  ).map((t) => t.id),
  ['t3'],
  'updated custom range',
);

// Project multi-select (empty shows all projects).
eq(
  filterTickets(tickets, { ...empty, projectIds: ['p2'] }, now).map((t) => t.id),
  ['t2'],
  'single project filter',
);
eq(
  filterTickets(tickets, { ...empty, projectIds: ['p1', 'p3'] }, now).map((t) => t.id),
  ['t1', 't3'],
  'multi-project filter',
);
eq(hasActiveTaskFilter({ ...empty, projectIds: ['p1'] }), true, 'project filter marks active');

// Combined filters narrow with logical AND and report active count.
const combined = {
  projectIds: ['p1'],
  title: 'kanban',
  importances: ['crucial' as TicketImportance],
  urgencies: ['asap' as TicketUrgency],
  created: { preset: '7d' as const, from: '', to: '' },
  updated: { preset: '24h' as const, from: '', to: '' },
};
eq(activeFilterCount(combined), 6, 'all 6 filter groups counted');
eq(filterTickets(tickets, combined, now).map((t) => t.id), ['t1'], 'combined AND filter');

// Persistence roundtrip and sanitization.
const customFilter = {
  projectIds: ['p1', 'p2'],
  title: 'sort',
  importances: ['crucial' as TicketImportance],
  urgencies: ['today' as TicketUrgency, 'asap' as TicketUrgency],
  created: { preset: 'custom' as const, from: '2026-12-01', to: '2026-12-09' },
  updated: { preset: '7d' as const, from: '', to: '' },
};
eq(
  deserializeTaskFilter(serializeTaskFilter(customFilter)),
  customFilter,
  'serialize/deserialize roundtrip',
);
eq(deserializeTaskFilter(null), empty, 'null raw returns empty filter');
eq(deserializeTaskFilter('{bad json'), empty, 'corrupt JSON returns empty filter');
eq(
  deserializeTaskFilter(
    JSON.stringify({
      projectIds: ['p1', '', 'p1', 42, 'p2'],
      title: 123,
      importances: ['crucial', 'bogus', 'crucial'],
      urgencies: ['asap', 'nope'],
      created: { preset: '7d', from: '2026-01-01', to: '2026-01-02' },
      updated: { preset: 'invalid', from: '2026-01-01', to: '' },
    }),
  ),
  {
    projectIds: ['p1', 'p2'],
    title: '',
    importances: ['crucial'],
    urgencies: ['asap'],
    created: { preset: '7d', from: '', to: '' },
    updated: { preset: 'any', from: '', to: '' },
  },
  'deserialize sanitizes invalid fields and deduplicates',
);

// Storage load/save helpers.
const backing = new Map<string, string>();
const mockStorage = {
  getItem: (key: string) => backing.get(key) ?? null,
  setItem: (key: string, value: string) => {
    backing.set(key, value);
  },
};
saveTaskFilter(customFilter, mockStorage);
eq(backing.has(TASK_FILTER_STORAGE_KEY), true, 'save writes under expected storage key');
eq(loadTaskFilter(mockStorage), customFilter, 'load restores saved filter');
eq(loadTaskFilter(null), empty, 'load with null storage returns empty');

// Prune deleted projects without breaking valid selections.
const pruned = pruneProjectFilter({ ...empty, projectIds: ['p1', 'deleted', 'p3'] }, ['p1', 'p2', 'p3']);
eq(pruned.projectIds, ['p1', 'p3'], 'prune removes unknown project IDs');
const unchanged = pruneProjectFilter({ ...empty, projectIds: ['p1'] }, ['p1', 'p2']);
eq(unchanged.projectIds, ['p1'], 'prune keeps valid project IDs');

console.log('taskFilter tests passed');
