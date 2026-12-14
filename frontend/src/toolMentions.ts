export interface HashToolOption {
  id: string;
  name: string;
  description: string;
  /** Plain-text token serialized into the prompt (e.g. "#Computer Use"). */
  token: string;
  accentColor: string;
  accentGlow: string;
}

export const COMPUTER_USE_TOOL: HashToolOption = {
  id: 'computer-use',
  name: 'Computer Use',
  description: 'See screen, click, type & control windows',
  token: '#Computer Use',
  accentColor: '#60a5fa',
  accentGlow: 'rgba(96, 165, 250, 0.45)',
};

export const HASH_TOOL_OPTIONS: readonly HashToolOption[] = [COMPUTER_USE_TOOL];

export interface HashToolTrigger {
  /** Offset of the '#' character within the text being inspected. */
  atIndex: number;
  /** Text typed after the '#' up to the caret. */
  query: string;
}

const MAX_QUERY_LENGTH = 40;

/**
 * Detects an in-progress # tool mention ending at the caret.
 * The '#' must start the text or follow whitespace so URL fragments and mid-word hashes never trigger it,
 * and '# ' (hash followed immediately by a space) is ignored so markdown headings stay untouched.
 */
export const findHashToolTrigger = (textBeforeCaret: string): HashToolTrigger | null => {
  const match = /(?:^|\s)#([^#\n]*)$/.exec(textBeforeCaret);
  if (!match) return null;
  const query = match[1];
  if (query.length > MAX_QUERY_LENGTH) return null;
  if (/^\s/.test(query)) return null;
  return { atIndex: textBeforeCaret.length - query.length - 1, query };
};

/**
 * Filters available # capability tools by query (case-insensitive substring match on name, id, or description).
 */
export const hashToolCandidates = (query: string): HashToolOption[] => {
  const q = query.trim().toLowerCase();
  if (!q) return [...HASH_TOOL_OPTIONS];
  return HASH_TOOL_OPTIONS.filter(
    (opt) =>
      opt.name.toLowerCase().includes(q) ||
      opt.id.toLowerCase().includes(q) ||
      opt.description.toLowerCase().includes(q),
  );
};

export const findHashToolById = (id: string | undefined): HashToolOption | undefined =>
  HASH_TOOL_OPTIONS.find((opt) => opt.id === id);

export const HASH_TOOL_PATTERN = /(?<=^|[\s(\[])#(?:"computer\s+use"|computer[\s_-]+use)(?=$|[\s.,!?;:)\]])/gi;
