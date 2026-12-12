import type {
  Ticket,
  TicketImportance,
  TicketStatus,
  TicketUrgency,
} from '../bindings/cardivore/internal/store/models.js';
import { sortColumnTickets } from './taskSort.ts';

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

// Active columns (todo, blocked, in_progress): sorted by urgency desc, then importance desc, then createdAt asc.
const activeTickets: Ticket[] = [
  mkTicket({ id: 'later-crucial', urgency: 'later' as TicketUrgency, importance: 'crucial' as TicketImportance }),
  mkTicket({ id: 'today-valuable', urgency: 'today' as TicketUrgency, importance: 'valuable' as TicketImportance }),
  mkTicket({ id: 'asap-important', urgency: 'asap' as TicketUrgency, importance: 'important' as TicketImportance }),
  mkTicket({ id: 'asap-crucial-newer', urgency: 'asap' as TicketUrgency, importance: 'crucial' as TicketImportance, createdAt: '2026-12-09T11:00:00Z' }),
  mkTicket({ id: 'asap-crucial-older', urgency: 'asap' as TicketUrgency, importance: 'crucial' as TicketImportance, createdAt: '2026-12-09T09:00:00Z' }),
  mkTicket({ id: 'week-crucial', urgency: 'this_week' as TicketUrgency, importance: 'crucial' as TicketImportance }),
  mkTicket({ id: 'today-crucial', urgency: 'today' as TicketUrgency, importance: 'crucial' as TicketImportance }),
];

const expectedActiveOrder = [
  'asap-crucial-older',
  'asap-crucial-newer',
  'asap-important',
  'today-crucial',
  'today-valuable',
  'week-crucial',
  'later-crucial',
];

for (const status of ['todo', 'blocked', 'in_progress'] as TicketStatus[]) {
  eq(
    sortColumnTickets(activeTickets, status).map((t) => t.id),
    expectedActiveOrder,
    `active sort for ${status}`,
  );
}

// Done and cancelled columns: most recently closed at the top, ignoring urgency/importance.
const closedTickets: Ticket[] = [
  mkTicket({
    id: 'done-oldest',
    status: 'done' as TicketStatus,
    urgency: 'asap' as TicketUrgency,
    importance: 'crucial' as TicketImportance,
    closedAt: '2026-12-09T08:00:00Z',
  }),
  mkTicket({
    id: 'done-newest',
    status: 'done' as TicketStatus,
    urgency: 'later' as TicketUrgency,
    importance: 'valuable' as TicketImportance,
    closedAt: '2026-12-09T12:30:00.250000Z',
  }),
  mkTicket({
    id: 'done-middle',
    status: 'done' as TicketStatus,
    urgency: 'today' as TicketUrgency,
    importance: 'important' as TicketImportance,
    closedAt: '2026-12-09T12:30:00.100000Z',
  }),
  mkTicket({
    id: 'done-legacy-fallback',
    status: 'done' as TicketStatus,
    closedAt: '',
    updatedAt: '2026-12-09T10:00:00Z',
  }),
];

eq(
  sortColumnTickets(closedTickets, 'done' as TicketStatus).map((t) => t.id),
  ['done-newest', 'done-middle', 'done-legacy-fallback', 'done-oldest'],
  'done column sorted by closedAt desc',
);

eq(
  sortColumnTickets(closedTickets, 'cancelled' as TicketStatus).map((t) => t.id),
  ['done-newest', 'done-middle', 'done-legacy-fallback', 'done-oldest'],
  'cancelled column sorted by closedAt desc',
);

console.log('taskSort tests passed');
