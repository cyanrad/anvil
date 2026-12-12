import type { Ticket, TicketStatus } from '../bindings/cardivore/internal/store/models.js';

const URGENCY_RANK: Record<string, number> = {
  asap: 3,
  today: 2,
  this_week: 1,
  later: 0,
};

const IMPORTANCE_RANK: Record<string, number> = {
  crucial: 2,
  important: 1,
  valuable: 0,
};

const parseTimestampParts = (iso: string): { ms: number; frac: string } => {
  if (!iso) return { ms: 0, frac: '' };
  const ms = Date.parse(iso);
  if (Number.isNaN(ms)) return { ms: 0, frac: '' };
  const match = /\.(\d+)/.exec(iso);
  const frac = match ? match[1].padEnd(9, '0').slice(0, 9) : '000000000';
  return { ms, frac };
};

const compareTimestampsAsc = (aIso: string, bIso: string): number => {
  const a = parseTimestampParts(aIso);
  const b = parseTimestampParts(bIso);
  if (a.ms !== b.ms) return a.ms - b.ms;
  if (a.frac !== b.frac) return a.frac < b.frac ? -1 : 1;
  return 0;
};

const closedTimestamp = (t: Ticket): string => t.closedAt || t.updatedAt || t.createdAt;

export const sortColumnTickets = (tickets: Ticket[], status: TicketStatus): Ticket[] => {
  const copy = [...tickets];

  if (status === 'done' || status === 'cancelled') {
    return copy.sort((a, b) => {
      const closedCmp = compareTimestampsAsc(closedTimestamp(b), closedTimestamp(a));
      if (closedCmp !== 0) return closedCmp;
      return a.id.localeCompare(b.id);
    });
  }

  return copy.sort((a, b) => {
    const urgDiff = (URGENCY_RANK[b.urgency] ?? -1) - (URGENCY_RANK[a.urgency] ?? -1);
    if (urgDiff !== 0) return urgDiff;

    const impDiff = (IMPORTANCE_RANK[b.importance] ?? -1) - (IMPORTANCE_RANK[a.importance] ?? -1);
    if (impDiff !== 0) return impDiff;

    const createdCmp = compareTimestampsAsc(a.createdAt, b.createdAt);
    if (createdCmp !== 0) return createdCmp;

    return a.id.localeCompare(b.id);
  });
};
