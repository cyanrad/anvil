import type { ChatMessagePart } from './chatTimeline.ts';

export interface NormalizedToolMeta {
  key: string;
  singular: string;
  plural: string;
}

/**
 * When a single contiguous activity section (between prose/checklist/question blocks)
 * has strictly more than this many Level-1 bullet points (thinking + grouped tool rows),
 * it collapses behind an outer `N tool calls` group.
 */
export const SECTION_COLLAPSE_THRESHOLD = 7;

const TOOL_CATEGORY_MAP: Record<string, NormalizedToolMeta> = {
  read: { key: 'read', singular: 'read', plural: 'reads' },
  read_file: { key: 'read', singular: 'read', plural: 'reads' },
  readfile: { key: 'read', singular: 'read', plural: 'reads' },
  view_file: { key: 'read', singular: 'read', plural: 'reads' },
  view_file_outline: { key: 'read', singular: 'read', plural: 'reads' },
  view_code_item: { key: 'read', singular: 'read', plural: 'reads' },
  read_notebook: { key: 'read', singular: 'read', plural: 'reads' },

  edit: { key: 'edit', singular: 'edit', plural: 'edits' },
  multiedit: { key: 'edit', singular: 'edit', plural: 'edits' },
  strreplace: { key: 'edit', singular: 'edit', plural: 'edits' },
  str_replace: { key: 'edit', singular: 'edit', plural: 'edits' },
  edit_file: { key: 'edit', singular: 'edit', plural: 'edits' },
  editfile: { key: 'edit', singular: 'edit', plural: 'edits' },
  replace_file_content: { key: 'edit', singular: 'edit', plural: 'edits' },
  multi_replace_file_content: { key: 'edit', singular: 'edit', plural: 'edits' },
  notebookedit: { key: 'edit', singular: 'edit', plural: 'edits' },

  write: { key: 'write', singular: 'write', plural: 'writes' },
  write_file: { key: 'write', singular: 'write', plural: 'writes' },
  writefile: { key: 'write', singular: 'write', plural: 'writes' },
  write_to_file: { key: 'write', singular: 'write', plural: 'writes' },
  create_file: { key: 'write', singular: 'write', plural: 'writes' },

  bash: { key: 'command', singular: 'command', plural: 'commands' },
  shell: { key: 'command', singular: 'command', plural: 'commands' },
  run_command: { key: 'command', singular: 'command', plural: 'commands' },
  execute_command: { key: 'command', singular: 'command', plural: 'commands' },
  terminal: { key: 'command', singular: 'command', plural: 'commands' },

  grep: { key: 'search', singular: 'search', plural: 'searches' },
  grep_search: { key: 'search', singular: 'search', plural: 'searches' },
  ripgrep: { key: 'search', singular: 'search', plural: 'searches' },
  search: { key: 'search', singular: 'search', plural: 'searches' },
  semsearch: { key: 'search', singular: 'search', plural: 'searches' },
  codebase_search: { key: 'search', singular: 'search', plural: 'searches' },

  glob: { key: 'lookup', singular: 'file lookup', plural: 'file lookups' },
  find_by_name: { key: 'lookup', singular: 'file lookup', plural: 'file lookups' },
  find_files: { key: 'lookup', singular: 'file lookup', plural: 'file lookups' },
  list_dir: { key: 'lookup', singular: 'file lookup', plural: 'file lookups' },
  ls: { key: 'lookup', singular: 'file lookup', plural: 'file lookups' },
  list_files: { key: 'lookup', singular: 'file lookup', plural: 'file lookups' },

  delete: { key: 'delete', singular: 'delete', plural: 'deletes' },
  delete_file: { key: 'delete', singular: 'delete', plural: 'deletes' },
  remove_file: { key: 'delete', singular: 'delete', plural: 'deletes' },

  webfetch: { key: 'web_fetch', singular: 'web fetch', plural: 'web fetches' },
  web_fetch: { key: 'web_fetch', singular: 'web fetch', plural: 'web fetches' },
  read_url_content: { key: 'web_fetch', singular: 'web fetch', plural: 'web fetches' },

  websearch: { key: 'web_search', singular: 'web search', plural: 'web searches' },
  web_search: { key: 'web_search', singular: 'web search', plural: 'web searches' },
  search_web: { key: 'web_search', singular: 'web search', plural: 'web searches' },
};

const UPPERCASE_TOKENS = new Set([
  'mcp',
  'api',
  'url',
  'id',
  'sql',
  'ui',
  'pr',
  'kb',
  'cli',
  'json',
  'html',
  'css',
]);

const humanizeIdentifier = (raw: string): string =>
  raw
    .replace(/([a-z0-9])([A-Z])/g, '$1 $2')
    .split(/[_\-\s]+/)
    .filter(Boolean)
    .map((word) => {
      const lower = word.toLowerCase();
      if (UPPERCASE_TOKENS.has(lower)) return lower.toUpperCase();
      return lower.charAt(0).toUpperCase() + lower.slice(1);
    })
    .join(' ');

/**
 * Normalizes noisy provider-prefixed MCP tool names (including legacy persisted messages)
 * into clean human-readable `<Server> • <Tool Name>` labels:
 * - `cardivore:get_project_page` -> `Cardivore • Get Project Page`
 * - `plugin-cursor-<hex>-cardivore:update_ticket` -> `Cardivore • Update Ticket`
 * - `plugin-<name>-<name>:<tool>` -> `<Name> • <Tool>`
 * - `mcp__<server>__<tool>` -> `<Server> • <Tool>`
 */
export const formatDisplayToolName = (rawName: string | undefined): string => {
  const trimmed = (rawName ?? '').trim();
  if (!trimmed) return '';

  const claudeMatch = /^mcp__([^_](?:.*?[^_])?)__(.+)$/i.exec(trimmed);
  if (claudeMatch) {
    const server = humanizeIdentifier(claudeMatch[1]);
    const tool = humanizeIdentifier(claudeMatch[2]);
    return tool ? `${server} • ${tool}` : server;
  }

  const colonIdx = trimmed.indexOf(':');
  if (colonIdx > 0) {
    let provider = trimmed.slice(0, colonIdx).trim();
    const tool = trimmed.slice(colonIdx + 1).trim();
    const lowerProvider = provider.toLowerCase();
    if (lowerProvider.startsWith('plugin-') && lowerProvider.endsWith('-cardivore')) {
      provider = 'cardivore';
    } else if (lowerProvider.startsWith('plugin-')) {
      const rest = provider.slice('plugin-'.length);
      if (rest.length > 1 && rest.length % 2 === 1) {
        const half = (rest.length - 1) / 2;
        if (rest[half] === '-' && rest.slice(0, half).toLowerCase() === rest.slice(half + 1).toLowerCase()) {
          provider = rest.slice(0, half);
        }
      }
    }
    const serverLabel = humanizeIdentifier(provider);
    const toolLabel = humanizeIdentifier(tool);
    return toolLabel ? `${serverLabel} • ${toolLabel}` : serverLabel;
  }

  if (/^[a-z]+[A-Z]/.test(trimmed)) {
    return humanizeIdentifier(trimmed);
  }

  return trimmed;
};

/** Maps provider-specific tool names (Claude, Cursor, Gemini, MCP) to a canonical grouping key and label. */
export const normalizeToolMeta = (rawName: string | undefined): NormalizedToolMeta => {
  const display = formatDisplayToolName(rawName);
  if (!display) {
    return { key: 'tool', singular: 'tool', plural: 'tools' };
  }
  const lower = display.toLowerCase();
  const known = TOOL_CATEGORY_MAP[lower];
  if (known) return known;

  return {
    key: lower,
    singular: display,
    plural: display,
  };
};

export interface CategoryToolGroup {
  kind: 'tool_group';
  id: string;
  groupKey: string;
  count: number;
  label: string;
  showCount: boolean;
  running: boolean;
  parts: ChatMessagePart[];
}

export type ActivityFeedItem =
  | { kind: 'thinking'; part: ChatMessagePart; partIndex: number }
  | CategoryToolGroup;

export interface ActivitySectionGroup {
  kind: 'activity_section';
  id: string;
  count: number;
  label: string;
  running: boolean;
  items: ActivityFeedItem[];
}

export type DisplayFeedItem =
  | { kind: 'part'; part: ChatMessagePart; partIndex: number }
  | CategoryToolGroup
  | ActivitySectionGroup;

const isActivityPart = (part: ChatMessagePart): boolean =>
  part.kind === 'thinking' || (part.kind === 'tool' && Boolean(part.tool));

/**
 * Groups consecutive same-category tool calls into etched category rows (`1 read`, `5 reads`, `2 edits`, etc.),
 * keeping `thinking` rows in chronological order.
 *
 * If a contiguous activity section (between prose/checklist/question blocks) contains more than
 * `SECTION_COLLAPSE_THRESHOLD` (7) bullet points (counting both `thinking` and grouped tool rows)
 * and includes at least one tool call, the entire section collapses under an outer `N tool calls`
 * parent that expands into those grouped category rows (`x reads` -> individual read cards, etc.).
 */
export const groupDisplayParts = (
  visibleParts: ReadonlyArray<ChatMessagePart>,
  messageStreaming = false,
): DisplayFeedItem[] => {
  const out: DisplayFeedItem[] = [];
  let i = 0;

  while (i < visibleParts.length) {
    const part = visibleParts[i];
    if (!isActivityPart(part)) {
      out.push({ kind: 'part', part, partIndex: i });
      i += 1;
      continue;
    }

    let end = i + 1;
    while (end < visibleParts.length && isActivityPart(visibleParts[end])) {
      end += 1;
    }

    // Level 1: group consecutive same-category tools while preserving thinking items in order.
    const bullets: ActivityFeedItem[] = [];
    let totalTools = 0;
    let cursor = i;
    while (cursor < end) {
      const cur = visibleParts[cursor];
      if (cur.kind === 'thinking') {
        bullets.push({ kind: 'thinking', part: cur, partIndex: cursor });
        cursor += 1;
        continue;
      }
      const meta = normalizeToolMeta(cur.tool?.name);
      const runParts: ChatMessagePart[] = [cur];
      let next = cursor + 1;
      while (next < end) {
        const candidate = visibleParts[next];
        if (candidate.kind !== 'tool' || !candidate.tool) break;
        if (normalizeToolMeta(candidate.tool.name).key !== meta.key) break;
        runParts.push(candidate);
        next += 1;
      }
      const count = runParts.length;
      totalTools += count;
      const isCountableCategory = meta.singular !== meta.plural;
      bullets.push({
        kind: 'tool_group',
        id: `cat-${cur.id}`,
        groupKey: meta.key,
        count,
        label: count === 1 ? meta.singular : meta.plural,
        showCount: isCountableCategory || count > 1,
        running: runParts.some((p) => p.tool?.status === 'running'),
        parts: runParts,
      });
      cursor = next;
    }

    // Level 2: collapse the section under `N tool calls` only when bullet count > 7.
    if (bullets.length > SECTION_COLLAPSE_THRESHOLD && totalTools > 0) {
      const isLastSpan = end === visibleParts.length;
      const tailPart = visibleParts[end - 1];
      const running =
        bullets.some((b) => b.kind === 'tool_group' && b.running) ||
        (messageStreaming && isLastSpan && tailPart.kind === 'thinking');

      out.push({
        kind: 'activity_section',
        id: `section-${visibleParts[i].id}`,
        count: totalTools,
        label: totalTools === 1 ? 'tool call' : 'tool calls',
        running,
        items: bullets,
      });
    } else {
      for (const b of bullets) {
        if (b.kind === 'thinking') {
          out.push({ kind: 'part', part: b.part, partIndex: b.partIndex });
        } else {
          out.push(b);
        }
      }
    }

    i = end;
  }

  return out;
};
