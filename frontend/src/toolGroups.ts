import type { ChatMessagePart } from './chatTimeline.ts';

export interface NormalizedToolMeta {
  key: string;
  singular: string;
  plural: string;
}

/**
 * When a single contiguous activity section (between prose/checklist/question blocks)
 * has strictly more than this many Level-1 bullet points (thinking + grouped tool rows),
 * it collapses behind an outer `N Tool Calls` group.
 */
export const SECTION_COLLAPSE_THRESHOLD = 7;

// Match provider aliases independently of display casing (ReadFile, read_file, read-file).
const categoryAlias = (name: string) => name.toLowerCase().replace(/[_\s-]+/g, '');
const categories = new Map<string, NormalizedToolMeta>();
function category(key: string, singular: string, plural: string, aliases: string[]) {
  const meta = { key, singular, plural };
  for (const alias of aliases) categories.set(categoryAlias(alias), meta);
}

category('read', 'Read', 'Reads', [
  'read', 'read_file', 'view_file', 'view_file_outline', 'view_code_item', 'read_notebook',
]);
category('edit', 'Edit', 'Edits', [
  'edit', 'multi_edit', 'str_replace', 'edit_file', 'replace_file_content', 'multi_replace_file_content', 'notebook_edit', 'apply_patch', 'file_change',
]);
category('write', 'Write', 'Writes', ['write', 'write_file', 'write_to_file', 'create_file']);
category('command', 'Command', 'Commands', ['bash', 'shell', 'run_command', 'execute_command', 'terminal', 'command_execution', 'exec_command', 'shell_command']);
category('search', 'Search', 'Searches', ['grep', 'grep_search', 'ripgrep', 'search', 'semsearch', 'codebase_search']);
category('lookup', 'File Lookup', 'File Lookups', ['glob', 'find_by_name', 'find_files', 'list_dir', 'ls', 'list_files']);
category('delete', 'Delete', 'Deletes', ['delete', 'delete_file', 'remove_file']);
category('web_fetch', 'Web Fetch', 'Web Fetches', ['web_fetch', 'read_url_content']);
category('web_search', 'Web Search', 'Web Searches', ['web_search', 'search_web']);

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
  'http',
  'https',
  'xml',
  'csv',
  'sdk',
]);

const humanizeIdentifier = (raw: string): string =>
  raw
    .replace(/([A-Z]+)([A-Z][a-z])/g, '$1 $2')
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
 * - `steel:get_project_page` -> `Steel • Get Project Page`
 * - `plugin-cursor-<hex>-steel:update_ticket` -> `Steel • Update Ticket`
 * - `plugin-<name>-<name>:<tool>` -> `<Name> • <Tool>`
 * - `mcp__<server>__<tool>` -> `<Server> • <Tool>`
 */
export const formatDisplayToolName = (rawName: string | undefined): string => {
  const trimmed = (rawName ?? '').trim();
  if (!trimmed) return '';

  const claudeMatch = /^mcp__([^_](?:.*?[^_])?)__(.+)$/i.exec(trimmed);
  if (claudeMatch) {
    const rawServer = claudeMatch[1].toLowerCase();
    const rawTool = claudeMatch[2];
    if ((rawServer === 'steel' || rawServer === 'steel_computer') && /^computer_/i.test(rawTool)) {
      return `Computer Use • ${humanizeIdentifier(rawTool.replace(/^computer_/i, ''))}`;
    }
    const server = humanizeIdentifier(claudeMatch[1]);
    const tool = humanizeIdentifier(rawTool);
    return tool ? `${server} • ${tool}` : server;
  }

  const colonIdx = trimmed.indexOf(':');
  if (colonIdx > 0) {
    let provider = trimmed.slice(0, colonIdx).trim();
    const tool = trimmed.slice(colonIdx + 1).trim();
    const lowerProvider = provider.toLowerCase();
    if (lowerProvider.startsWith('plugin-') && lowerProvider.endsWith('-steel')) {
      provider = 'steel';
    } else if (lowerProvider.startsWith('plugin-')) {
      const rest = provider.slice('plugin-'.length);
      if (rest.length > 1 && rest.length % 2 === 1) {
        const half = (rest.length - 1) / 2;
        if (rest[half] === '-' && rest.slice(0, half).toLowerCase() === rest.slice(half + 1).toLowerCase()) {
          provider = rest.slice(0, half);
        }
      }
    }
    if ((provider.toLowerCase() === 'steel' || provider.toLowerCase() === 'steel_computer') && /^computer_/i.test(tool)) {
      return `Computer Use • ${humanizeIdentifier(tool.replace(/^computer_/i, ''))}`;
    }
    const serverLabel = humanizeIdentifier(provider);
    const toolLabel = humanizeIdentifier(tool);
    return toolLabel ? `${serverLabel} • ${toolLabel}` : serverLabel;
  }

  if (/^computer_/i.test(trimmed)) {
    return `Computer Use • ${humanizeIdentifier(trimmed.replace(/^computer_/i, ''))}`;
  }

  return humanizeIdentifier(trimmed);
};

/** Maps provider-specific tool names (Claude, Cursor, Gemini, MCP) to a canonical grouping key and label. */
export const normalizeToolMeta = (rawName: string | undefined): NormalizedToolMeta => {
  const known = categories.get(categoryAlias(rawName ?? ''));
  if (known) return known;

  const display = formatDisplayToolName(rawName);
  if (!display) {
    return { key: 'tool', singular: 'Tool', plural: 'Tools' };
  }

  return {
    key: display.toLowerCase(),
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
 * Groups consecutive same-category tool calls into etched category rows (`1 Read`, `5 Reads`, `2 Edits`, etc.),
 * keeping `thinking` rows in chronological order.
 *
 * If a contiguous activity section (between prose/checklist/question blocks) contains more than
 * `SECTION_COLLAPSE_THRESHOLD` (7) bullet points (counting both `thinking` and grouped tool rows)
 * and includes at least one tool call, the entire section collapses under an outer `N Tool Calls`
 * parent that expands into those grouped category rows (`x Reads` -> individual read cards, etc.).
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

    // Level 2: collapse the section under `N Tool Calls` only when bullet count > 7.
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
        label: totalTools === 1 ? 'Tool Call' : 'Tool Calls',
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
