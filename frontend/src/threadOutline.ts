export const MIN_OUTLINE_MESSAGES = 5;
export const MAX_SUMMARY_CHARS = 25;

export interface OutlineSourceMessage {
  id: string;
  role: 'user' | 'assistant';
  text: string;
  summary?: string;
  attachments?: readonly { name?: string }[];
}

export interface ThreadOutlineItem {
  messageId: string;
  turnNumber: number;
  summary: string;
  hasGeneratedSummary: boolean;
  fullText: string;
}

export const clampSummary = (raw: string, maxChars = MAX_SUMMARY_CHARS): string => {
  const normalized = raw.replace(/\s+/g, ' ').trim();
  if (!normalized) return '';
  const chars = Array.from(normalized);
  if (chars.length <= maxChars) return normalized;
  return chars.slice(0, maxChars).join('').trimEnd();
};

const clampFallbackWords = (raw: string, maxChars = MAX_SUMMARY_CHARS): string => {
  const normalized = raw.replace(/\s+/g, ' ').trim();
  if (!normalized) return '';
  const chars = Array.from(normalized);
  if (chars.length <= maxChars) return normalized;
  // Reserve 1 char for ellipsis and avoid slicing mid-word when a clean boundary exists.
  const slice = chars.slice(0, Math.max(1, maxChars - 1)).join('');
  const lastSpace = slice.lastIndexOf(' ');
  const base = lastSpace >= Math.floor(maxChars * 0.45) ? slice.slice(0, lastSpace) : slice;
  return `${base.trimEnd()}…`;
};

export const deriveFallbackSummary = (
  text: string,
  attachments?: readonly { name?: string }[],
): string => {
  // Unwrap @"ticket title" mentions into plain words for compact summaries.
  const cleaned = text.replace(/@"([^"]+)"/g, '$1').replace(/[`*_#]+/g, ' ');
  const fromText = clampFallbackWords(cleaned);
  if (fromText) return fromText;

  const firstAtt = attachments?.find((a) => a.name && a.name.trim())?.name?.trim();
  if (firstAtt) return clampFallbackWords(firstAtt);
  return 'Message';
};

export const buildThreadOutline = (
  messages: readonly OutlineSourceMessage[],
): ThreadOutlineItem[] => {
  if (messages.length < MIN_OUTLINE_MESSAGES) return [];
  const items: ThreadOutlineItem[] = [];
  let turnNumber = 0;
  for (const msg of messages) {
    if (msg.role !== 'user') continue;
    turnNumber += 1;
    const generated = clampSummary(msg.summary ?? '');
    const summary = generated || deriveFallbackSummary(msg.text, msg.attachments);
    const fullText = msg.text.trim() || summary;
    items.push({
      messageId: msg.id,
      turnNumber,
      summary,
      hasGeneratedSummary: generated.length > 0,
      fullText,
    });
  }
  return items;
};

export const needsOutlineBackfill = (
  messages: readonly OutlineSourceMessage[],
): boolean => {
  if (messages.length < MIN_OUTLINE_MESSAGES) return false;
  for (const msg of messages) {
    if (msg.role !== 'user') continue;
    if (clampSummary(msg.summary ?? '') !== '') continue;
    if (msg.text.trim() !== '' || (msg.attachments?.length ?? 0) > 0) {
      return true;
    }
  }
  return false;
};

export const applyMessageSummary = <
  T extends { id: string; persistedId?: string; summary?: string },
>(
  messages: readonly T[],
  messageId: string,
  summary: string,
): T[] => {
  const clean = clampSummary(summary);
  if (!messageId || !clean) return messages as T[];
  let changed = false;
  const next = messages.map((m) => {
    if ((m.id === messageId || m.persistedId === messageId) && m.summary !== clean) {
      changed = true;
      return { ...m, summary: clean };
    }
    return m;
  });
  return changed ? next : (messages as T[]);
};

export const findActiveOutlineId = (
  positions: readonly { id: string; top: number }[],
  anchorOffset = 72,
  atBottom = false,
): string | null => {
  if (positions.length === 0) return null;
  if (atBottom) return positions[positions.length - 1].id;
  let active = positions[0].id;
  for (const pos of positions) {
    if (pos.top <= anchorOffset) {
      active = pos.id;
    } else {
      break;
    }
  }
  return active;
};
