import hljs from 'highlight.js';
import { detectHighlightLang } from './gitMeta.ts';

export interface DiffLineLike {
  kind: string;
  content: string;
}

export interface TextRange {
  start: number;
  end: number;
}

const MAX_HIGHLIGHT_CHARS = 200_000;
const MAX_INLINE_LCS_CELLS = 40_000;

export const escapeHtml = (s: string): string =>
  s
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;');

/**
 * Splits highlight.js HTML into per-line fragments while balancing open `<span>` tags
 * across line breaks so multi-line comments/strings remain valid self-contained HTML
 * when rendered inside separate table rows.
 */
export const splitHighlightedHtmlLines = (html: string): string[] => {
  const rawLines = html.split('\n');
  const openTags: string[] = [];
  const out: string[] = new Array(rawLines.length);
  const tagRe = /<(\/?)span\b[^>]*>/g;

  for (let i = 0; i < rawLines.length; i += 1) {
    const raw = rawLines[i];
    const prefix = openTags.join('');

    tagRe.lastIndex = 0;
    let m: RegExpExecArray | null;
    while ((m = tagRe.exec(raw)) !== null) {
      if (m[1] === '/') {
        openTags.pop();
      } else {
        openTags.push(m[0]);
      }
    }

    const suffix = openTags.length > 0 ? '</span>'.repeat(openTags.length) : '';
    out[i] = prefix + raw + suffix;
  }

  return out;
};

/**
 * Highlights a full source text block for a file path and returns balanced per-line HTML strings.
 */
export const highlightCodeLines = (content: string, filePath: string): string[] => {
  const lang = detectHighlightLang(filePath);
  if (lang && content.length <= MAX_HIGHLIGHT_CHARS && hljs.getLanguage(lang)) {
    try {
      const html = hljs.highlight(content, { language: lang, ignoreIllegals: true }).value;
      return splitHighlightedHtmlLines(html);
    } catch {
      // Fall back to escaped plain text.
    }
  }
  return escapeHtml(content).split('\n');
};

const tokenizeInline = (line: string): string[] => {
  const matches = line.match(/\s+|[^\s\w]+|\w+/g);
  return matches ?? (line ? [line] : []);
};

/**
 * Computes changed character ranges on a paired deleted + added line using token-level LCS.
 * Returns empty ranges if the lines share no meaningful similarity (so full-line replacements
 * stay visually clean without redundant marks).
 */
export const computeWordDiffRanges = (
  oldText: string,
  newText: string,
): { oldRanges: TextRange[]; newRanges: TextRange[] } => {
  if (!oldText || !newText || oldText === newText) {
    return { oldRanges: [], newRanges: [] };
  }
  const a = tokenizeInline(oldText);
  const b = tokenizeInline(newText);
  if (a.length * b.length > MAX_INLINE_LCS_CELLS) {
    return { oldRanges: [], newRanges: [] };
  }

  let prefix = 0;
  while (prefix < a.length && prefix < b.length && a[prefix] === b[prefix]) {
    prefix += 1;
  }
  let suffix = 0;
  while (
    suffix < a.length - prefix &&
    suffix < b.length - prefix &&
    a[a.length - 1 - suffix] === b[b.length - 1 - suffix]
  ) {
    suffix += 1;
  }

  const midA = a.slice(prefix, a.length - suffix);
  const midB = b.slice(prefix, b.length - suffix);
  const m = midA.length;
  const n = midB.length;

  const width = n + 1;
  const dp = new Int32Array((m + 1) * width);
  for (let i = m - 1; i >= 0; i -= 1) {
    for (let j = n - 1; j >= 0; j -= 1) {
      if (midA[i] === midB[j]) {
        dp[i * width + j] = dp[(i + 1) * width + (j + 1)] + 1;
      } else {
        const down = dp[(i + 1) * width + j];
        const right = dp[i * width + (j + 1)];
        dp[i * width + j] = down >= right ? down : right;
      }
    }
  }

  const oldChangedFlags = new Uint8Array(a.length);
  const newChangedFlags = new Uint8Array(b.length);
  let commonNonWsChars = 0;
  let totalNonWsChars = 0;

  for (let i = 0; i < prefix; i += 1) {
    const trimmed = a[i].trim();
    if (trimmed) commonNonWsChars += trimmed.length;
  }
  for (let i = 0; i < suffix; i += 1) {
    const trimmed = a[a.length - 1 - i].trim();
    if (trimmed) commonNonWsChars += trimmed.length;
  }

  let i = 0;
  let j = 0;
  while (i < m && j < n) {
    if (midA[i] === midB[j]) {
      const trimmed = midA[i].trim();
      if (trimmed) commonNonWsChars += trimmed.length;
      i += 1;
      j += 1;
    } else if (dp[(i + 1) * width + j] >= dp[i * width + (j + 1)]) {
      oldChangedFlags[prefix + i] = 1;
      i += 1;
    } else {
      newChangedFlags[prefix + j] = 1;
      j += 1;
    }
  }
  while (i < m) {
    oldChangedFlags[prefix + i] = 1;
    i += 1;
  }
  while (j < n) {
    newChangedFlags[prefix + j] = 1;
    j += 1;
  }

  for (const tok of a) totalNonWsChars += tok.trim().length;
  for (const tok of b) totalNonWsChars += tok.trim().length;

  // Skip inline marks when two lines are mostly unrelated (< 25% shared non-whitespace chars).
  if (totalNonWsChars === 0 || (commonNonWsChars * 2) / totalNonWsChars < 0.25) {
    return { oldRanges: [], newRanges: [] };
  }

  const collectRanges = (tokens: string[], flags: Uint8Array): TextRange[] => {
    const ranges: TextRange[] = [];
    let pos = 0;
    for (let k = 0; k < tokens.length; k += 1) {
      const len = tokens[k].length;
      if (flags[k]) {
        const prev = ranges[ranges.length - 1];
        if (prev && prev.end === pos) {
          prev.end = pos + len;
        } else {
          ranges.push({ start: pos, end: pos + len });
        }
      }
      pos += len;
    }
    return ranges;
  };

  return {
    oldRanges: collectRanges(a, oldChangedFlags),
    newRanges: collectRanges(b, newChangedFlags),
  };
};

/**
 * Wraps visible plain-text character ranges inside an already syntax-highlighted HTML line
 * with `<mark class="...">...</mark>` while keeping all existing `<span>` tags balanced.
 */
export const wrapHtmlRanges = (
  html: string,
  ranges: readonly TextRange[],
  className: string,
): string => {
  if (!html || ranges.length === 0) return html;

  let out = '';
  let visPos = 0;
  let rangeIdx = 0;
  let inMark = false;
  let idx = 0;

  const closeMark = (): void => {
    if (inMark) {
      out += '</mark>';
      inMark = false;
    }
  };

  while (idx < html.length) {
    // Advance past finished ranges.
    while (rangeIdx < ranges.length && visPos >= ranges[rangeIdx].end) {
      rangeIdx += 1;
    }

    const ch = html[idx];
    if (ch === '<') {
      const gt = html.indexOf('>', idx);
      if (gt < 0) {
        out += html.slice(idx);
        break;
      }
      // Close active <mark> before crossing any span boundary so HTML nesting stays valid.
      closeMark();
      out += html.slice(idx, gt + 1);
      idx = gt + 1;
      continue;
    }

    const shouldMark =
      rangeIdx < ranges.length &&
      visPos >= ranges[rangeIdx].start &&
      visPos < ranges[rangeIdx].end;

    if (shouldMark && !inMark) {
      out += `<mark class="${className}">`;
      inMark = true;
    } else if (!shouldMark && inMark) {
      closeMark();
    }

    if (ch === '&') {
      const semi = html.indexOf(';', idx);
      if (semi > idx && semi - idx <= 10) {
        out += html.slice(idx, semi + 1);
        idx = semi + 1;
        visPos += 1;
        continue;
      }
    }

    out += ch;
    idx += 1;
    visPos += 1;
  }

  closeMark();
  return out;
};

/**
 * Highlights all lines in a diff hunk by running syntax highlighting separately on the
 * old-side (`context` + `del`) and new-side (`context` + `add`) streams so multi-line
 * syntax constructs stay intact, then overlays subtle word-level change marks on paired
 * `del` / `add` lines.
 */
export const highlightHunkLines = (
  lines: readonly DiffLineLike[],
  filePath: string,
): string[] => {
  if (lines.length === 0) return [];

  const oldRaw: string[] = [];
  const newRaw: string[] = [];
  const oldSlot: number[] = new Array(lines.length).fill(-1);
  const newSlot: number[] = new Array(lines.length).fill(-1);

  for (let i = 0; i < lines.length; i += 1) {
    const line = lines[i];
    if (line.kind === 'del') {
      oldSlot[i] = oldRaw.length;
      oldRaw.push(line.content);
    } else if (line.kind === 'add') {
      newSlot[i] = newRaw.length;
      newRaw.push(line.content);
    } else if (line.kind === 'context') {
      oldSlot[i] = oldRaw.length;
      oldRaw.push(line.content);
      newSlot[i] = newRaw.length;
      newRaw.push(line.content);
    }
  }

  const oldHighlighted =
    oldRaw.length > 0 ? highlightCodeLines(oldRaw.join('\n'), filePath) : [];
  const newHighlighted =
    newRaw.length > 0 ? highlightCodeLines(newRaw.join('\n'), filePath) : [];

  const result: string[] = new Array(lines.length);
  for (let i = 0; i < lines.length; i += 1) {
    const line = lines[i];
    if (line.kind === 'del') {
      result[i] = oldHighlighted[oldSlot[i]] ?? escapeHtml(line.content);
    } else if (line.kind === 'add' || line.kind === 'context') {
      result[i] = newHighlighted[newSlot[i]] ?? escapeHtml(line.content);
    } else {
      result[i] = escapeHtml(line.content);
    }
  }

  // Pair contiguous del/add blocks for subtle word-level change highlights.
  let idx = 0;
  while (idx < lines.length) {
    if (lines[idx].kind !== 'del') {
      idx += 1;
      continue;
    }
    const delStart = idx;
    while (idx < lines.length && lines[idx].kind === 'del') idx += 1;
    const delEnd = idx;
    const addStart = idx;
    while (idx < lines.length && lines[idx].kind === 'add') idx += 1;
    const addEnd = idx;

    const pairs = Math.min(delEnd - delStart, addEnd - addStart);
    for (let p = 0; p < pairs; p += 1) {
      const di = delStart + p;
      const ai = addStart + p;
      const { oldRanges, newRanges } = computeWordDiffRanges(
        lines[di].content,
        lines[ai].content,
      );
      if (oldRanges.length > 0) {
        result[di] = wrapHtmlRanges(result[di], oldRanges, 'diff-word-del');
      }
      if (newRanges.length > 0) {
        result[ai] = wrapHtmlRanges(result[ai], newRanges, 'diff-word-add');
      }
    }
  }

  return result;
};
