// Persists which projects are collapsed in the chat history drawer, across app restarts.
export const HISTORY_COLLAPSE_STORAGE_KEY = 'cardivore:history:collapsed:v1';

export type CollapsedProjects = ReadonlySet<string>;

export const deserializeCollapsedProjects = (raw: string | null | undefined): Set<string> => {
  if (!raw) return new Set();
  try {
    const parsed: unknown = JSON.parse(raw);
    if (!Array.isArray(parsed)) return new Set();
    return new Set(parsed.filter((id): id is string => typeof id === 'string' && id !== ''));
  } catch {
    return new Set();
  }
};

export const serializeCollapsedProjects = (collapsed: CollapsedProjects): string =>
  JSON.stringify([...collapsed].sort());

export const loadCollapsedProjects = (storage?: Pick<Storage, 'getItem'> | null): Set<string> => {
  if (!storage) return new Set();
  try {
    return deserializeCollapsedProjects(storage.getItem(HISTORY_COLLAPSE_STORAGE_KEY));
  } catch {
    return new Set();
  }
};

export const saveCollapsedProjects = (
  collapsed: CollapsedProjects,
  storage?: Pick<Storage, 'setItem'> | null,
): void => {
  if (!storage) return;
  try {
    storage.setItem(HISTORY_COLLAPSE_STORAGE_KEY, serializeCollapsedProjects(collapsed));
  } catch {
    // Storage can be full or unavailable; collapsing still works for this session.
  }
};

export const toggleCollapsedProject = (collapsed: CollapsedProjects, projectId: string): Set<string> => {
  const next = new Set(collapsed);
  if (next.has(projectId)) {
    next.delete(projectId);
  } else {
    next.add(projectId);
  }
  return next;
};
