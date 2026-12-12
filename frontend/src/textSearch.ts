export interface TextMatch {
  from: number;
  to: number;
}

export interface TextSegment<T> {
  item: T;
  start: number;
  end: number;
}

export interface MappedSpan<T> {
  startItem: T;
  startOffset: number;
  endItem: T;
  endOffset: number;
}

export const MAX_SEARCH_MATCHES = 5000;

/**
 * Finds all non-overlapping occurrences of `query` inside `source`.
 */
export function findTextMatches(
  source: string,
  query: string,
  caseSensitive = false,
  maxMatches = MAX_SEARCH_MATCHES,
): TextMatch[] {
  if (!source || !query || maxMatches <= 0) return [];
  const haystack = caseSensitive ? source : source.toLowerCase();
  const needle = caseSensitive ? query : query.toLowerCase();
  if (!needle) return [];

  const matches: TextMatch[] = [];
  const step = needle.length;
  let idx = 0;

  while (idx <= haystack.length - step && matches.length < maxMatches) {
    const found = haystack.indexOf(needle, idx);
    if (found < 0) break;
    matches.push({ from: found, to: found + step });
    idx = found + step;
  }

  return matches;
}

/**
 * Advances or rewinds the active match index with wrap-around.
 */
export function stepMatchIndex(current: number, total: number, delta: 1 | -1): number {
  if (total <= 0) return -1;
  if (current < 0 || current >= total) {
    return delta > 0 ? 0 : total - 1;
  }
  return (current + delta + total) % total;
}

/**
 * Picks the first match at or after `cursorOffset` (wrapping to 0 if none follow).
 */
export function findNearestMatchIndex(matches: readonly TextMatch[], cursorOffset: number): number {
  if (matches.length === 0) return -1;
  const target = Math.max(0, cursorOffset);
  for (let i = 0; i < matches.length; i++) {
    if (matches[i].from >= target) return i;
  }
  return 0;
}

/**
 * Maps a [from, to) character range on concatenated text segments back to the underlying
 * start/end segment items and local offsets (e.g. DOM Text nodes across syntax-highlight spans).
 */
export function mapMatchToSegments<T>(
  segments: readonly TextSegment<T>[],
  from: number,
  to: number,
): MappedSpan<T> | null {
  if (segments.length === 0 || to <= from || from < 0) return null;

  let startSeg: TextSegment<T> | null = null;
  let endSeg: TextSegment<T> | null = null;

  // Binary search for the segment containing `from`.
  let lo = 0;
  let hi = segments.length - 1;
  while (lo <= hi) {
    const mid = (lo + hi) >> 1;
    const seg = segments[mid];
    if (from < seg.start) {
      hi = mid - 1;
    } else if (from >= seg.end) {
      lo = mid + 1;
    } else {
      startSeg = seg;
      // Scan forward from `mid` to locate the segment containing `to - 1`.
      const endTarget = to - 1;
      for (let i = mid; i < segments.length; i++) {
        const candidate = segments[i];
        if (endTarget >= candidate.start && endTarget < candidate.end) {
          endSeg = candidate;
          break;
        }
      }
      break;
    }
  }

  if (!startSeg || !endSeg) return null;
  return {
    startItem: startSeg.item,
    startOffset: from - startSeg.start,
    endItem: endSeg.item,
    endOffset: to - endSeg.start,
  };
}

/**
 * Extracts a clean pre-fill search query from the user's current text selection.
 * Rejects empty, multi-line, or excessively long selections.
 */
export function extractSelectionQuery(raw: string, maxLen = 120): string {
  if (!raw || raw.includes('\n') || raw.includes('\r')) return '';
  const trimmed = raw.trim();
  if (!trimmed || trimmed.length > maxLen) return '';
  return trimmed;
}
