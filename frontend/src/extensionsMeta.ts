import type {
  ExtensionStatus,
  MCPServerInfo,
  ProviderExtensions,
  SkillInfo,
} from '../bindings/cardivore/internal/agent/models.js';

export type ExtensionFilter = 'all' | 'active' | 'error';

export interface ExtensionStatusVisual {
  label: string;
  color: string;
  glow: string;
  bg: string;
  border: string;
}

export const EXTENSION_STATUS_META: Record<string, ExtensionStatusVisual> = {
  active: {
    label: 'Active',
    color: '#4ade80',
    glow: 'rgba(74, 222, 128, 0.55)',
    bg: 'rgba(74, 222, 128, 0.08)',
    border: 'rgba(74, 222, 128, 0.24)',
  },
  error: {
    label: 'Error',
    color: '#f87171',
    glow: 'rgba(248, 113, 113, 0.6)',
    bg: 'rgba(248, 113, 113, 0.1)',
    border: 'rgba(248, 113, 113, 0.28)',
  },
  disabled: {
    label: 'Disabled',
    color: '#71717a',
    glow: 'rgba(113, 113, 122, 0.3)',
    bg: 'rgba(113, 113, 122, 0.08)',
    border: 'rgba(113, 113, 122, 0.22)',
  },
  unknown: {
    label: 'Unchecked',
    color: '#fbbf24',
    glow: 'rgba(251, 191, 36, 0.45)',
    bg: 'rgba(251, 191, 36, 0.08)',
    border: 'rgba(251, 191, 36, 0.24)',
  },
};

export const extensionStatusMeta = (status: ExtensionStatus | string): ExtensionStatusVisual =>
  EXTENSION_STATUS_META[status] ?? EXTENSION_STATUS_META.unknown;

export interface ExtensionCounts {
  total: number;
  active: number;
  error: number;
  disabled: number;
}

export const countByStatus = (items: ReadonlyArray<{ status: ExtensionStatus | string }> | null | undefined): ExtensionCounts => {
  const list = items ?? [];
  let active = 0;
  let error = 0;
  let disabled = 0;
  for (const item of list) {
    if (item.status === 'active') active += 1;
    else if (item.status === 'error') error += 1;
    else if (item.status === 'disabled') disabled += 1;
  }
  return { total: list.length, active, error, disabled };
};

export const summarizeProviderExtensions = (
  ext: ProviderExtensions | null | undefined,
): { mcps: ExtensionCounts; skills: ExtensionCounts; totalErrors: number } => {
  const mcps = countByStatus(ext?.mcps);
  const skills = countByStatus(ext?.skills);
  return {
    mcps,
    skills,
    totalErrors: mcps.error + skills.error,
  };
};

const matchesStatusFilter = (status: ExtensionStatus | string, filter: ExtensionFilter): boolean => {
  if (filter === 'all') return true;
  if (filter === 'active') return status === 'active';
  if (filter === 'error') return status === 'error';
  return true;
};

export const filterMCPs = (
  items: ReadonlyArray<MCPServerInfo> | null | undefined,
  query: string,
  filter: ExtensionFilter,
): MCPServerInfo[] => {
  const list = items ?? [];
  const q = query.trim().toLowerCase();
  return list.filter((m) => {
    if (!matchesStatusFilter(m.status, filter)) return false;
    if (!q) return true;
    return (
      m.name.toLowerCase().includes(q) ||
      (m.source ?? '').toLowerCase().includes(q) ||
      (m.target ?? '').toLowerCase().includes(q) ||
      (m.detail ?? '').toLowerCase().includes(q) ||
      (m.transport ?? '').toLowerCase().includes(q)
    );
  });
};

export const filterSkills = (
  items: ReadonlyArray<SkillInfo> | null | undefined,
  query: string,
  filter: ExtensionFilter,
): SkillInfo[] => {
  const list = items ?? [];
  const q = query.trim().toLowerCase();
  return list.filter((s) => {
    if (!matchesStatusFilter(s.status, filter)) return false;
    if (!q) return true;
    return (
      s.name.toLowerCase().includes(q) ||
      (s.source ?? '').toLowerCase().includes(q) ||
      (s.description ?? '').toLowerCase().includes(q) ||
      (s.detail ?? '').toLowerCase().includes(q)
    );
  });
};
