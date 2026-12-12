export interface PageHistory {
  entries: string[];
  index: number;
}

const MAX_HISTORY = 50;

export const createPageHistory = (initialPageId = ''): PageHistory =>
  initialPageId ? { entries: [initialPageId], index: 0 } : { entries: [], index: -1 };

/** Pushes a new page visit onto the history stack, truncating any forward branch. */
export const pushPageHistory = (history: PageHistory, pageId: string): PageHistory => {
  const id = pageId.trim();
  if (!id) return history;
  if (history.index >= 0 && history.entries[history.index] === id) {
    return history;
  }
  const base = history.index >= 0 ? history.entries.slice(0, history.index + 1) : [];
  const entries = [...base, id];
  if (entries.length > MAX_HISTORY) {
    entries.splice(0, entries.length - MAX_HISTORY);
  }
  return { entries, index: entries.length - 1 };
};

const findNextValidIndex = (
  history: PageHistory,
  direction: 'back' | 'forward',
  validIds?: ReadonlySet<string>,
): number => {
  const delta = direction === 'back' ? -1 : 1;
  const currentId = history.index >= 0 ? history.entries[history.index] : '';
  for (let i = history.index + delta; i >= 0 && i < history.entries.length; i += delta) {
    const candidate = history.entries[i];
    if (candidate === currentId) continue;
    if (!validIds || validIds.has(candidate)) {
      return i;
    }
  }
  return -1;
};

export const canGoBack = (history: PageHistory, validIds?: ReadonlySet<string>): boolean =>
  findNextValidIndex(history, 'back', validIds) >= 0;

export const canGoForward = (history: PageHistory, validIds?: ReadonlySet<string>): boolean =>
  findNextValidIndex(history, 'forward', validIds) >= 0;

export const stepPageHistory = (
  history: PageHistory,
  direction: 'back' | 'forward',
  validIds?: ReadonlySet<string>,
): { history: PageHistory; pageId: string | null } => {
  const targetIdx = findNextValidIndex(history, direction, validIds);
  if (targetIdx < 0) {
    return { history, pageId: null };
  }
  return {
    history: { entries: history.entries, index: targetIdx },
    pageId: history.entries[targetIdx],
  };
};

/** Removes a deleted page ID from the history stack and collapses adjacent duplicates. */
export const prunePageHistory = (history: PageHistory, removedPageId: string): PageHistory => {
  if (!removedPageId || history.entries.length === 0) return history;
  const nextEntries: string[] = [];
  let nextIndex = -1;

  for (let i = 0; i < history.entries.length; i++) {
    const id = history.entries[i];
    if (id === removedPageId) continue;
    if (nextEntries.length > 0 && nextEntries[nextEntries.length - 1] === id) {
      if (i <= history.index) nextIndex = nextEntries.length - 1;
      continue;
    }
    nextEntries.push(id);
    if (i <= history.index) {
      nextIndex = nextEntries.length - 1;
    }
  }

  if (nextEntries.length === 0) {
    return { entries: [], index: -1 };
  }
  if (nextIndex < 0) {
    nextIndex = 0;
  }
  return { entries: nextEntries, index: nextIndex };
};
