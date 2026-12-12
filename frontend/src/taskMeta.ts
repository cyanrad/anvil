import {
  TicketStatus,
  TicketImportance,
  TicketUrgency,
} from '../bindings/cardivore/internal/store/models.js';

export interface BadgeOption<T extends string> {
  value: T;
  label: string;
  color: string;
  glow: string;
}

export const STATUS_COLUMNS: BadgeOption<TicketStatus>[] = [
  { value: TicketStatus.StatusTodo, label: 'To Do', color: '#71717a', glow: 'rgba(113, 113, 122, 0.5)' },
  { value: TicketStatus.StatusBlocked, label: 'Blocked', color: '#f87171', glow: 'rgba(248, 113, 113, 0.7)' },
  { value: TicketStatus.StatusInProgress, label: 'In Progress', color: '#60a5fa', glow: 'rgba(96, 165, 250, 0.7)' },
  { value: TicketStatus.StatusDone, label: 'Done', color: '#4ade80', glow: 'rgba(74, 222, 128, 0.7)' },
];

export const IMPORTANCE_OPTIONS: BadgeOption<TicketImportance>[] = [
  { value: TicketImportance.ImportanceValuable, label: 'Valuable', color: '#a1a1aa', glow: 'rgba(161, 161, 170, 0.5)' },
  { value: TicketImportance.ImportanceImportant, label: 'Important', color: '#facc15', glow: 'rgba(250, 204, 21, 0.7)' },
  { value: TicketImportance.ImportanceCrucial, label: 'Crucial', color: '#f87171', glow: 'rgba(248, 113, 113, 0.7)' },
];

export const URGENCY_OPTIONS: BadgeOption<TicketUrgency>[] = [
  { value: TicketUrgency.UrgencyLater, label: 'Later', color: '#a1a1aa', glow: 'rgba(161, 161, 170, 0.5)' },
  { value: TicketUrgency.UrgencyThisWeek, label: 'This Week', color: '#60a5fa', glow: 'rgba(96, 165, 250, 0.7)' },
  { value: TicketUrgency.UrgencyToday, label: 'Today', color: '#facc15', glow: 'rgba(250, 204, 21, 0.7)' },
  { value: TicketUrgency.UrgencyASAP, label: 'ASAP', color: '#f87171', glow: 'rgba(248, 113, 113, 0.7)' },
];

export const importanceMeta = (value: TicketImportance): BadgeOption<TicketImportance> =>
  IMPORTANCE_OPTIONS.find((o) => o.value === value) ?? IMPORTANCE_OPTIONS[0];

export const urgencyMeta = (value: TicketUrgency): BadgeOption<TicketUrgency> =>
  URGENCY_OPTIONS.find((o) => o.value === value) ?? URGENCY_OPTIONS[0];
