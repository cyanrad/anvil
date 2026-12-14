export interface HashToolOption {
  id: string;
  name: string;
  description: string;
  /** Plain-text token serialized into the prompt. */
  token: string;
}

export const COMPUTER_USE_TOOL: HashToolOption = {
  id: 'computer-use',
  name: 'Computer',
  description: 'See screen, click, type & control windows',
  token: '#Computer',
};

export const IMAGE_TOOL: HashToolOption = {
  id: 'image',
  name: 'Image',
  description: 'Generate an image from a description',
  token: '#Image',
};

const HASH_TOOL_OPTIONS = [COMPUTER_USE_TOOL, IMAGE_TOOL];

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
export const hashToolCandidates = (query: string, supportsImageGeneration = false): HashToolOption[] => {
  const q = query.trim().toLowerCase();
  return HASH_TOOL_OPTIONS.filter(
    (opt) =>
      (opt !== IMAGE_TOOL || supportsImageGeneration) &&
      (opt.name.toLowerCase().includes(q) ||
        opt.id.includes(q) ||
        opt.description.toLowerCase().includes(q)),
  );
};

export const findHashToolById = (id: string | undefined): HashToolOption | undefined =>
  HASH_TOOL_OPTIONS.find((opt) => opt.id === id);

// Consume quoted ticket titles first so their contents stay plain when restoring queued text.
const HASH_TOOL_PATTERN = /@"[^"\r\n]+"|(?<=^|[\s(\[])#(?:"computer\s+use"|computer(?:[\s_-]+use)?|image)(?=$|[\s.,!?;:)\]])/gi;

export type HashToolSegment =
  | { kind: 'text'; text: string }
  | { kind: 'tool'; tool: HashToolOption; raw: string };

export const splitHashToolSegments = (text: string): HashToolSegment[] => {
  if (!text.includes('#')) return text ? [{ kind: 'text', text }] : [];
  const out: HashToolSegment[] = [];
  let last = 0;
  for (const match of text.matchAll(HASH_TOOL_PATTERN)) {
    const raw = match[0];
    if (raw.startsWith('@')) continue;
    if (match.index > last) out.push({ kind: 'text', text: text.slice(last, match.index) });
    const tool = raw.toLowerCase() === IMAGE_TOOL.token.toLowerCase() ? IMAGE_TOOL : COMPUTER_USE_TOOL;
    out.push({ kind: 'tool', tool, raw });
    last = match.index + raw.length;
  }
  if (last < text.length) out.push({ kind: 'text', text: text.slice(last) });
  return out;
};
