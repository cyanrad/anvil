import type { ChatMessagePart } from './chatTimeline.ts';
import { splitUserTicketMentions, type TicketMentionRef } from './promptSerialize.ts';

export interface CopyableAssistantMessage {
  text: string;
  parts?: ChatMessagePart[];
}

/**
 * Extracts clean markdown output from an assistant message for clipboard copy,
 * combining all text parts while excluding internal thinking, tool logs, and checklists.
 */
export const extractAssistantCopyText = (msg: CopyableAssistantMessage): string => {
  const parts = msg.parts ?? [];
  if (parts.length > 0) {
    const chunks = parts
      .filter((p) => p.kind === 'text' && typeof p.text === 'string' && p.text.trim().length > 0)
      .map((p) => (p.text ?? '').trim());
    if (chunks.length > 0) {
      return chunks.join('\n\n');
    }
  }
  return (msg.text ?? '').trim();
};

/**
 * Extracts deduplicated ticket IDs for any @"Ticket Title" mentions inside a prompt string.
 */
export const extractTicketIdsFromText = <T extends TicketMentionRef>(
  text: string,
  tickets: readonly T[],
): string[] => {
  const segments = splitUserTicketMentions(text, tickets);
  const ids: string[] = [];
  const seen = new Set<string>();
  for (const seg of segments) {
    if (seg.kind === 'ticket' && !seen.has(seg.ticket.id)) {
      seen.add(seg.ticket.id);
      ids.push(seg.ticket.id);
    }
  }
  return ids;
};
