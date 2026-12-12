export interface WikiLinkMatch {
  /** Start offset within the line (inclusive) */
  from: number;
  /** End offset within the line (exclusive) */
  to: number;
  raw: string;
  /** Target page title (stripped of #heading and |alias) */
  target: string;
  /** Optional heading anchor after # */
  heading: string;
  /** Optional display alias after | */
  alias: string;
  /** Final visible label */
  display: string;
}

export interface MarkdownImageMatch {
  from: number;
  to: number;
  raw: string;
  alt: string;
  src: string;
  width?: number;
}

const MIN_PARSED_IMAGE_WIDTH = 40;
const MAX_PARSED_IMAGE_WIDTH = 4000;

/**
 * Parses Obsidian-style image alt text with optional width suffix:
 * - "System Map|420" -> { alt: "System Map", width: 420 }
 * - "System Map|420x300" -> { alt: "System Map", width: 420 }
 * - "|420" or "420" -> { alt: "", width: 420 }
 * - "System Map" -> { alt: "System Map" }
 */
export const parseImageAltSpec = (rawAlt: string): { alt: string; width?: number } => {
  const pipeIdx = rawAlt.lastIndexOf('|');
  if (pipeIdx !== -1) {
    const sizePart = rawAlt.slice(pipeIdx + 1).trim();
    const sizeMatch = sizePart.match(/^(\d+)(?:x\d+)?$/i);
    if (sizeMatch) {
      const w = Number.parseInt(sizeMatch[1], 10);
      if (w >= MIN_PARSED_IMAGE_WIDTH && w <= MAX_PARSED_IMAGE_WIDTH) {
        return { alt: rawAlt.slice(0, pipeIdx).trim(), width: w };
      }
    }
  }
  const bareSize = rawAlt.trim().match(/^(\d+)(?:x\d+)?$/i);
  if (bareSize) {
    const w = Number.parseInt(bareSize[1], 10);
    if (w >= MIN_PARSED_IMAGE_WIDTH && w <= MAX_PARSED_IMAGE_WIDTH) {
      return { alt: '', width: w };
    }
  }
  return { alt: rawAlt };
};

export const formatImageAltWithWidth = (alt: string, width?: number | null): string => {
  const cleanAlt = alt.trim();
  if (!width || !Number.isFinite(width) || width <= 0) return cleanAlt;
  const rounded = Math.round(width);
  return cleanAlt ? `${cleanAlt}|${rounded}` : `|${rounded}`;
};

/** Updates or clears the `|width` specifier inside a single markdown image token `![alt](src)`. */
export const applyMarkdownImageWidth = (rawToken: string, width: number | null): string => {
  const match = rawToken.match(/^!\[([^\]]*)\](\([\s\S]*\))$/);
  if (!match) return rawToken;
  const { alt } = parseImageAltSpec(match[1]);
  const nextAlt = width !== null ? formatImageAltWithWidth(alt, width) : alt;
  return `![${nextAlt}]${match[2]}`;
};

/**
 * Mirrors internal/store/knowledge.go SlugifyPageTitle so client-side
 * [[Page Link]] resolution matches backend slug lookup identically.
 */
export const slugifyPageTitle = (title: string): string => {
  const lower = title.trim().toLowerCase();
  let out = '';
  let lastDash = false;
  for (let i = 0; i < lower.length; i++) {
    const ch = lower[i];
    if ((ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9')) {
      out += ch;
      lastDash = false;
    } else if (out.length > 0 && !lastDash) {
      out += '-';
      lastDash = true;
    }
  }
  return out.replace(/-+$/, '') || 'page';
};

/** Returns [start, end) ranges covered by inline `code` spans on a single line. */
export const findInlineCodeRanges = (line: string): Array<[number, number]> => {
  const ranges: Array<[number, number]> = [];
  let i = 0;
  while (i < line.length) {
    if (line[i] === '`') {
      let ticks = 1;
      while (i + ticks < line.length && line[i + ticks] === '`') ticks++;
      const delim = '`'.repeat(ticks);
      const closeIdx = line.indexOf(delim, i + ticks);
      if (closeIdx !== -1) {
        ranges.push([i, closeIdx + ticks]);
        i = closeIdx + ticks;
        continue;
      }
      i += ticks;
      continue;
    }
    i++;
  }
  return ranges;
};

const overlapsAny = (from: number, to: number, ranges: Array<[number, number]>): boolean =>
  ranges.some(([a, b]) => from < b && to > a);

/** Parses Obsidian [[Target]], [[Target|Alias]], and [[Target#Section|Alias]] links on a line. */
export const parseWikiLinksInLine = (line: string): WikiLinkMatch[] => {
  const codeRanges = findInlineCodeRanges(line);
  const matches: WikiLinkMatch[] = [];
  const re = /\[\[([^[\]\n]+?)\]\]/g;
  let m: RegExpExecArray | null;
  while ((m = re.exec(line)) !== null) {
    const from = m.index;
    const to = from + m[0].length;
    if (from > 0 && line[from - 1] === '\\') continue;
    if (overlapsAny(from, to, codeRanges)) continue;

    const inner = m[1].trim();
    if (!inner) continue;

    let targetPart = inner;
    let alias = '';
    const pipeIdx = inner.indexOf('|');
    if (pipeIdx !== -1) {
      targetPart = inner.slice(0, pipeIdx).trim();
      alias = inner.slice(pipeIdx + 1).trim();
    }

    let target = targetPart;
    let heading = '';
    const hashIdx = targetPart.indexOf('#');
    if (hashIdx !== -1) {
      target = targetPart.slice(0, hashIdx).trim();
      heading = targetPart.slice(hashIdx + 1).trim();
    }

    if (!target) continue;
    const display = alias || (heading ? `${target} › ${heading}` : target);
    matches.push({ from, to, raw: m[0], target, heading, alias, display });
  }
  return matches;
};

/** Parses markdown image syntax `![alt](src)` and Obsidian `![alt|width](src)` on a single line. */
export const parseMarkdownImagesInLine = (line: string): MarkdownImageMatch[] => {
  const codeRanges = findInlineCodeRanges(line);
  const matches: MarkdownImageMatch[] = [];
  const re = /!\[([^\]]*)\]\(([^)\s]+(?:\s+"[^"]*")?)\)/g;
  let m: RegExpExecArray | null;
  while ((m = re.exec(line)) !== null) {
    const from = m.index;
    const to = from + m[0].length;
    if (overlapsAny(from, to, codeRanges)) continue;
    const { alt, width } = parseImageAltSpec(m[1]);
    // Strip optional title suffix inside parens: `url "title"`
    const rawTarget = m[2].trim();
    const src = rawTarget.replace(/\s+"[^"]*"$/, '').replace(/^<|>$/g, '');
    if (!src) continue;
    matches.push({ from, to, raw: m[0], alt, src, width });
  }
  return matches;
};

/** Resolves a knowledge-base relative asset path (`assets/<file>`) to the Wails middleware URL. */
export const resolveKnowledgeAssetUrl = (projectId: string, src: string): string => {
  const trimmed = src.trim();
  if (
    trimmed.startsWith('http://') ||
    trimmed.startsWith('https://') ||
    trimmed.startsWith('data:') ||
    trimmed.startsWith('blob:') ||
    trimmed.startsWith('/kb-assets/')
  ) {
    return trimmed;
  }
  const normalized = trimmed.replace(/^\.?\//, '');
  if (normalized.startsWith('assets/')) {
    const filename = normalized.slice('assets/'.length);
    if (filename && !filename.includes('/') && !filename.includes('..') && projectId) {
      return `/kb-assets/${encodeURIComponent(projectId)}/${encodeURIComponent(filename)}`;
    }
  }
  return trimmed;
};

/** Extracts unique wiki-link target page names from a full markdown document. */
export const extractAllWikiTargets = (content: string): string[] => {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const line of content.split(/\r?\n/)) {
    for (const link of parseWikiLinksInLine(line)) {
      const slug = slugifyPageTitle(link.target);
      if (seen.has(slug)) continue;
      seen.add(slug);
      out.push(link.target);
    }
  }
  return out;
};

/** Resolves a [[target]] string against a list of pages by exact title or slug. */
export const findPageByWikiTarget = <T extends { id: string; slug: string; title: string }>(
  pages: T[],
  target: string,
): T | undefined => {
  const trimmed = target.trim();
  if (!trimmed) return undefined;
  const lower = trimmed.toLowerCase();
  const slug = slugifyPageTitle(trimmed);
  return (
    pages.find((p) => p.title.trim().toLowerCase() === lower) ??
    pages.find((p) => p.slug === slug)
  );
};

const scoreTitleMatch = (title: string, slug: string, query: string): number => {
  const q = query.trim().toLowerCase();
  if (!q) return 0;
  const t = title.trim().toLowerCase();
  const s = slug.toLowerCase();

  if (t === q || s === q) return 1000;
  if (t.startsWith(q)) return 800 - (t.length - q.length);
  const subIdx = t.indexOf(q);
  if (subIdx !== -1) return 600 - subIdx * 4 - (t.length - q.length) * 0.1;

  // Multi-token check: every whitespace-separated word must appear in title or slug.
  const tokens = q.split(/\s+/).filter(Boolean);
  if (tokens.length > 1 && tokens.every((tok) => t.includes(tok) || s.includes(tok))) {
    return 450 - t.length * 0.1;
  }

  // Subsequence fallback (e.g. "af" -> "Auth Flow")
  let qi = 0;
  let spread = 0;
  let firstHit = -1;
  for (let i = 0; i < t.length && qi < q.length; i++) {
    if (t[i] === q[qi]) {
      if (firstHit === -1) firstHit = i;
      spread = i - firstHit;
      qi++;
    }
  }
  if (qi === q.length) {
    return 250 - spread - firstHit;
  }
  return 0;
};

/**
 * Computes Obsidian-style Quick Switcher candidates:
 * - Empty query: up to `recentLimit` (default 5) most recently visited existing pages.
 * - Non-empty query: all pages ranked by title/slug match quality.
 */
export const quickSwitchPages = <T extends { id: string; slug: string; title: string }>(
  pages: T[],
  recentIds: string[],
  query: string,
  recentLimit = 5,
): T[] => {
  const trimmed = query.trim();
  if (!trimmed) {
    const byId = new Map(pages.map((p) => [p.id, p]));
    const out: T[] = [];
    const seen = new Set<string>();
    for (const id of recentIds) {
      const p = byId.get(id);
      if (p && !seen.has(p.id)) {
        seen.add(p.id);
        out.push(p);
        if (out.length >= recentLimit) break;
      }
    }
    return out;
  }

  return pages
    .map((p) => ({ page: p, score: scoreTitleMatch(p.title, p.slug, trimmed) }))
    .filter((item) => item.score > 0)
    .sort((a, b) => b.score - a.score || a.page.title.localeCompare(b.page.title))
    .map((item) => item.page);
};
