import { COMPUTER_USE_TOOL, HASH_TOOL_PATTERN, type HashToolOption } from './toolMentions.ts';

// Structural node shape so the serializer runs on real DOM nodes and on plain objects in unit tests.
export interface PromptNode {
  nodeType: number;
  nodeName: string;
  data?: string;
  childNodes: ArrayLike<PromptNode>;
  dataset?: { ticketTitle?: string; toolId?: string; toolToken?: string };
  classList?: { contains(token: string): boolean };
}

export const CHIP_CLASS = 'ticket-chip';
export const TOOL_CHIP_CLASS = 'tool-chip';

const TEXT_NODE = 3;
const ELEMENT_NODE = 1;
const BLOCK_TAGS = new Set(['DIV', 'P', 'LI', 'PRE', 'BLOCKQUOTE', 'H1', 'H2', 'H3', 'H4', 'H5', 'H6']);

export const isChipNode = (node: PromptNode | null | undefined): boolean =>
  !!node && node.nodeType === ELEMENT_NODE && !!node.classList?.contains(CHIP_CLASS);

export const isToolChipNode = (node: PromptNode | null | undefined): boolean =>
  !!node && node.nodeType === ELEMENT_NODE && !!node.classList?.contains(TOOL_CHIP_CLASS);

export const isAnyChipNode = (node: PromptNode | null | undefined): boolean =>
  isChipNode(node) || isToolChipNode(node);

const isEmptyText = (node: PromptNode): boolean => node.nodeType === TEXT_NODE && !node.data;

/**
 * Flattens the prompt editor DOM into the plain text sent to the agent.
 * Ticket chips become @"<title>". Lines follow Chromium's contenteditable model: each block starts a new line,
 * and a <br> that ends its block only holds an empty line open instead of adding another one.
 */
export const serializePrompt = (root: PromptNode): string => {
  let out = '';
  let started = false;
  let pendingBreak = false;

  const emit = (s: string): void => {
    if (pendingBreak && started) out += '\n';
    pendingBreak = false;
    started = true;
    out += s;
  };

  const walk = (parent: PromptNode): void => {
    const kids = Array.from(parent.childNodes);
    kids.forEach((child, i) => {
      if (child.nodeType === TEXT_NODE) {
        if (child.data) emit(child.data.replace(/\u00a0/g, ' '));
      } else if (isChipNode(child)) {
        emit(`@"${child.dataset?.ticketTitle ?? ''}"`);
      } else if (isToolChipNode(child)) {
        emit(child.dataset?.toolToken ?? COMPUTER_USE_TOOL.token);
      } else if (child.nodeName === 'BR') {
        const trailing = kids.slice(i + 1).every(isEmptyText);
        emit(trailing ? '' : '\n');
      } else if (child.nodeType === ELEMENT_NODE) {
        const block = BLOCK_TAGS.has(child.nodeName);
        if (block) pendingBreak = true;
        walk(child);
        if (block) pendingBreak = true;
      }
    });
  };

  walk(root);
  return out;
};

export interface TicketMentionRef {
  id: string;
  title: string;
}

export type UserMessageSegment<T extends TicketMentionRef = TicketMentionRef> =
  | { kind: 'text'; text: string }
  | { kind: 'ticket'; ticket: T; raw: string }
  | { kind: 'tool'; tool: HashToolOption; raw: string };

const splitHashToolSegments = <T extends TicketMentionRef>(
  text: string,
): UserMessageSegment<T>[] => {
  if (!text || !text.includes('#')) {
    return text ? [{ kind: 'text', text }] : [];
  }
  const out: UserMessageSegment<T>[] = [];
  const pattern = new RegExp(HASH_TOOL_PATTERN.source, 'gi');
  let last = 0;
  let match: RegExpExecArray | null;
  while ((match = pattern.exec(text)) !== null) {
    if (match.index > last) {
      out.push({ kind: 'text', text: text.slice(last, match.index) });
    }
    out.push({ kind: 'tool', tool: COMPUTER_USE_TOOL, raw: match[0] });
    last = match.index + match[0].length;
  }
  if (last < text.length) {
    out.push({ kind: 'text', text: text.slice(last) });
  }
  return out;
};

/**
 * Splits a sent user message into plain text, @"<ticket>" references matching known tickets,
 * and #Computer Use capability tokens.
 */
export const splitUserTicketMentions = <T extends TicketMentionRef>(
  text: string,
  tickets: readonly T[],
): UserMessageSegment<T>[] => {
  if (!text) return [];
  if (tickets.length === 0 || !text.includes('@"')) {
    return splitHashToolSegments<T>(text);
  }

  const byTitle = new Map<string, T>();
  for (const t of tickets) {
    const key = t.title.trim().toLowerCase();
    if (key && !byTitle.has(key)) byTitle.set(key, t);
  }
  if (byTitle.size === 0) {
    return splitHashToolSegments<T>(text);
  }

  const segments: UserMessageSegment<T>[] = [];
  const pattern = /@"([^"\r\n]+)"/g;
  let lastIndex = 0;
  let match: RegExpExecArray | null;

  while ((match = pattern.exec(text)) !== null) {
    const ticket = byTitle.get(match[1].trim().toLowerCase());
    if (!ticket) continue;
    if (match.index > lastIndex) {
      segments.push(...splitHashToolSegments<T>(text.slice(lastIndex, match.index)));
    }
    segments.push({ kind: 'ticket', ticket, raw: match[0] });
    lastIndex = match.index + match[0].length;
  }

  if (lastIndex < text.length) {
    segments.push(...splitHashToolSegments<T>(text.slice(lastIndex)));
  }
  return segments;
};
