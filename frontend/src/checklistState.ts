import type { ChecklistItem } from './agentMeta.ts';
import type { ChatMessagePart } from './chatTimeline.ts';

export const checklistPartKey = (msgId: string, partId: string): string => `${msgId}:${partId}`;

/**
 * Splits visible assistant message parts into body parts (tools, thinking, questions, prose)
 * and checklist parts so checklists always render at the bottom of the message and never split
 * contiguous tool/thinking activity sections.
 */
export const partitionChecklistParts = (
  parts: ReadonlyArray<ChatMessagePart>,
): { bodyParts: ChatMessagePart[]; checklistParts: ChatMessagePart[] } => {
  const bodyParts: ChatMessagePart[] = [];
  const checklistParts: ChatMessagePart[] = [];
  for (const part of parts) {
    if (part.kind === 'checklist' && part.checklist && part.checklist.items.length > 0) {
      checklistParts.push(part);
    } else {
      bodyParts.push(part);
    }
  }
  return { bodyParts, checklistParts };
};

export const checklistProgress = (
  items: ReadonlyArray<ChecklistItem>,
): { done: number; total: number; pct: number } => {
  const activeItems = items.filter((item) => item.status !== 'cancelled');
  const total = activeItems.length || items.length;
  const done = activeItems.filter((item) => item.status === 'completed').length;
  return { done, total, pct: total > 0 ? Math.round((done / total) * 100) : 0 };
};

export const getActiveChecklistItem = (
  items: ReadonlyArray<ChecklistItem>,
): ChecklistItem | undefined => items.find((item) => item.status === 'in_progress');

/**
 * Resolves whether a checklist card should be expanded:
 * - Honors a manual user toggle override when present.
 * - Otherwise stays expanded while the message is actively streaming and auto-collapses
 *   into a compact bar once the turn finishes.
 */
export const isChecklistOpen = (
  manualOverrides: Readonly<Record<string, boolean>>,
  msgId: string,
  partId: string,
  streaming: boolean,
): boolean => {
  const key = checklistPartKey(msgId, partId);
  if (key in manualOverrides) return manualOverrides[key];
  return streaming;
};

/**
 * Toggles a checklist's open state. When toggling returns the card to its current default
 * state (e.g., re-expanding during streaming), the override is cleared so the card still
 * auto-collapses normally once the turn finishes.
 */
export const toggleChecklistOpen = (
  manualOverrides: Readonly<Record<string, boolean>>,
  key: string,
  currentlyOpen: boolean,
  defaultOpen: boolean,
): Record<string, boolean> => {
  const nextOpen = !currentlyOpen;
  if (nextOpen === defaultOpen) {
    if (!(key in manualOverrides)) return { ...manualOverrides };
    const { [key]: _removed, ...rest } = manualOverrides;
    return rest;
  }
  return {
    ...manualOverrides,
    [key]: nextOpen,
  };
};
