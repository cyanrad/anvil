import type {
  Ticket,
  TicketImportance,
  TicketUrgency,
} from '../bindings/cardivore/internal/store/models.js';

export type DateFilterPreset = 'any' | 'today' | '24h' | '7d' | '30d' | 'custom';

export interface DateFilter {
  preset: DateFilterPreset;
  from: string; // YYYY-MM-DD (local date, inclusive)
  to: string; // YYYY-MM-DD (local date, inclusive)
}

export interface TaskFilterState {
  projectIds: string[];
  title: string;
  importances: TicketImportance[];
  urgencies: TicketUrgency[];
  created: DateFilter;
  updated: DateFilter;
}

export const TASK_FILTER_STORAGE_KEY = 'cardivore:tasks:filter:v1';

const VALID_IMPORTANCES = new Set<string>(['valuable', 'important', 'crucial']);
const VALID_URGENCIES = new Set<string>(['later', 'this_week', 'today', 'asap']);
const VALID_DATE_PRESETS = new Set<string>(['any', 'today', '24h', '7d', '30d', 'custom']);

export const DATE_FILTER_OPTIONS: { value: DateFilterPreset; label: string }[] = [
  { value: 'any', label: 'Any' },
  { value: 'today', label: 'Today' },
  { value: '24h', label: '24h' },
  { value: '7d', label: '7d' },
  { value: '30d', label: '30d' },
  { value: 'custom', label: 'Range' },
];

export const createEmptyDateFilter = (): DateFilter => ({
  preset: 'any',
  from: '',
  to: '',
});

export const createEmptyTaskFilter = (): TaskFilterState => ({
  projectIds: [],
  title: '',
  importances: [],
  urgencies: [],
  created: createEmptyDateFilter(),
  updated: createEmptyDateFilter(),
});

const HOUR_MS = 3_600_000;
const DAY_MS = 24 * HOUR_MS;

const parseLocalDateBound = (yyyyMmDd: string, endOfDay: boolean): number | null => {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(yyyyMmDd.trim());
  if (!match) return null;
  const year = Number(match[1]);
  const month = Number(match[2]) - 1;
  const day = Number(match[3]);
  const dt = endOfDay
    ? new Date(year, month, day, 23, 59, 59, 999)
    : new Date(year, month, day, 0, 0, 0, 0);
  const ms = dt.getTime();
  return Number.isNaN(ms) ? null : ms;
};

export const isDateFilterActive = (df: DateFilter): boolean => {
  if (df.preset === 'any') return false;
  if (df.preset === 'custom') return df.from.trim() !== '' || df.to.trim() !== '';
  return true;
};

export const hasActiveTaskFilter = (f: TaskFilterState): boolean =>
  f.projectIds.length > 0 ||
  f.title.trim() !== '' ||
  f.importances.length > 0 ||
  f.urgencies.length > 0 ||
  isDateFilterActive(f.created) ||
  isDateFilterActive(f.updated);

export const activeFilterCount = (f: TaskFilterState): number => {
  let count = 0;
  if (f.projectIds.length > 0) count += 1;
  if (f.title.trim() !== '') count += 1;
  if (f.importances.length > 0) count += 1;
  if (f.urgencies.length > 0) count += 1;
  if (isDateFilterActive(f.created)) count += 1;
  if (isDateFilterActive(f.updated)) count += 1;
  return count;
};

const matchesDateFilter = (isoTimestamp: string, df: DateFilter, nowMs: number): boolean => {
  if (!isDateFilterActive(df)) return true;

  const ts = Date.parse(isoTimestamp);
  if (Number.isNaN(ts)) return false;

  switch (df.preset) {
    case 'today': {
      const now = new Date(nowMs);
      const startOfDay = new Date(now.getFullYear(), now.getMonth(), now.getDate(), 0, 0, 0, 0).getTime();
      return ts >= startOfDay;
    }
    case '24h':
      return ts >= nowMs - DAY_MS;
    case '7d':
      return ts >= nowMs - 7 * DAY_MS;
    case '30d':
      return ts >= nowMs - 30 * DAY_MS;
    case 'custom': {
      const fromMs = df.from.trim() ? parseLocalDateBound(df.from, false) : null;
      const toMs = df.to.trim() ? parseLocalDateBound(df.to, true) : null;
      if (fromMs !== null && ts < fromMs) return false;
      if (toMs !== null && ts > toMs) return false;
      return true;
    }
    default:
      return true;
  }
};

export const filterTickets = (
  tickets: Ticket[],
  filter: TaskFilterState,
  nowMs: number = Date.now(),
): Ticket[] => {
  const hasProjects = filter.projectIds.length > 0;
  const titleQuery = filter.title.trim().toLowerCase();
  const hasImp = filter.importances.length > 0;
  const hasUrg = filter.urgencies.length > 0;
  const checkCreated = isDateFilterActive(filter.created);
  const checkUpdated = isDateFilterActive(filter.updated);

  if (!hasProjects && !titleQuery && !hasImp && !hasUrg && !checkCreated && !checkUpdated) {
    return tickets;
  }

  return tickets.filter((t) => {
    if (hasProjects && !filter.projectIds.includes(t.projectId)) return false;
    if (titleQuery && !t.title.toLowerCase().includes(titleQuery)) return false;
    if (hasImp && !filter.importances.includes(t.importance)) return false;
    if (hasUrg && !filter.urgencies.includes(t.urgency)) return false;
    if (checkCreated && !matchesDateFilter(t.createdAt, filter.created, nowMs)) return false;
    if (checkUpdated && !matchesDateFilter(t.updatedAt, filter.updated, nowMs)) return false;
    return true;
  });
};

const uniqueStrings = (value: unknown): string[] => {
  if (!Array.isArray(value)) return [];
  const seen = new Set<string>();
  const out: string[] = [];
  for (const item of value) {
    if (typeof item !== 'string') continue;
    const trimmed = item.trim();
    if (!trimmed || seen.has(trimmed)) continue;
    seen.add(trimmed);
    out.push(trimmed);
  }
  return out;
};

const parseDateFilter = (value: unknown): DateFilter => {
  if (!value || typeof value !== 'object') return createEmptyDateFilter();
  const rec = value as Record<string, unknown>;
  const preset =
    typeof rec.preset === 'string' && VALID_DATE_PRESETS.has(rec.preset)
      ? (rec.preset as DateFilterPreset)
      : 'any';
  if (preset !== 'custom') {
    return { preset, from: '', to: '' };
  }
  return {
    preset,
    from: typeof rec.from === 'string' ? rec.from : '',
    to: typeof rec.to === 'string' ? rec.to : '',
  };
};

export const serializeTaskFilter = (filter: TaskFilterState): string => JSON.stringify(filter);

export const deserializeTaskFilter = (raw: string | null | undefined): TaskFilterState => {
  if (!raw || typeof raw !== 'string') return createEmptyTaskFilter();
  try {
    const parsed: unknown = JSON.parse(raw);
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      return createEmptyTaskFilter();
    }
    const rec = parsed as Record<string, unknown>;
    return {
      projectIds: uniqueStrings(rec.projectIds),
      title: typeof rec.title === 'string' ? rec.title : '',
      importances: uniqueStrings(rec.importances).filter((v) =>
        VALID_IMPORTANCES.has(v),
      ) as TicketImportance[],
      urgencies: uniqueStrings(rec.urgencies).filter((v) =>
        VALID_URGENCIES.has(v),
      ) as TicketUrgency[],
      created: parseDateFilter(rec.created),
      updated: parseDateFilter(rec.updated),
    };
  } catch {
    return createEmptyTaskFilter();
  }
};

export const loadTaskFilter = (
  storage?: Pick<Storage, 'getItem'> | null,
): TaskFilterState => {
  if (!storage) return createEmptyTaskFilter();
  try {
    return deserializeTaskFilter(storage.getItem(TASK_FILTER_STORAGE_KEY));
  } catch {
    return createEmptyTaskFilter();
  }
};

export const saveTaskFilter = (
  filter: TaskFilterState,
  storage?: Pick<Storage, 'setItem'> | null,
): void => {
  if (!storage) return;
  try {
    storage.setItem(TASK_FILTER_STORAGE_KEY, serializeTaskFilter(filter));
  } catch {
    // Ignore storage quota or security errors in restricted WebView contexts.
  }
};

export const pruneProjectFilter = (
  filter: TaskFilterState,
  validProjectIds: readonly string[],
): TaskFilterState => {
  if (filter.projectIds.length === 0) return filter;
  const valid = new Set(validProjectIds);
  const next = filter.projectIds.filter((id) => valid.has(id));
  if (next.length === filter.projectIds.length) return filter;
  return { ...filter, projectIds: next };
};
