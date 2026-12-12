import type { Ticket, TicketStatus } from '../bindings/cardivore/internal/store/models.js';
import { sortColumnTickets } from './taskSort.ts';

export const MENTION_LIMIT = 5;

// Done and cancelled tickets are closed work and never offered as @ mentions.
// Literal values keep this module free of the Wails runtime so it stays unit-testable under plain Node.
const CLOSED_STATUSES: ReadonlySet<TicketStatus> = new Set(['done', 'cancelled'] as TicketStatus[]);

/**
 * Returns open tickets matching the query (case-insensitive) ordered by Kanban priority
 * (urgency descending, then importance descending, then oldest created first).
 */
export const mentionCandidates = (tickets: Ticket[], query: string, limit = MENTION_LIMIT): Ticket[] => {
  const q = query.trim().toLowerCase();
  const matching = tickets.filter(
    (ticket) => !CLOSED_STATUSES.has(ticket.status) && (!q || ticket.title.toLowerCase().includes(q)),
  );
  return sortColumnTickets(matching, 'todo' as TicketStatus).slice(0, limit);
};

export interface MentionTrigger {
  /** Offset of the '@' character within the text being inspected. */
  atIndex: number;
  /** Text typed after the '@' up to the caret. */
  query: string;
}

const MAX_QUERY_LENGTH = 60;

/**
 * Detects an in-progress @ mention ending at the caret.
 * The '@' must start the text or follow whitespace so e-mail addresses never trigger it.
 */
export const findMentionTrigger = (textBeforeCaret: string): MentionTrigger | null => {
  const match = /(?:^|\s)@([^@\n]*)$/.exec(textBeforeCaret);
  if (!match) return null;
  const query = match[1];
  if (query.length > MAX_QUERY_LENGTH) return null;
  // "@ " means the user typed a literal at-sign, not a mention.
  if (/^\s/.test(query)) return null;
  return { atIndex: textBeforeCaret.length - query.length - 1, query };
};
