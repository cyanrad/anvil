import type { ChatMessagePart } from './chatTimeline.ts';

export const thinkingPartKey = (msgId: string, partId: string): string => `${msgId}:${partId}`;

/**
 * Returns true when the given thinking part represents the model's current live activity
 * (the message is actively streaming and this thinking block is the latest visible part).
 */
export const isThinkingPartActive = (
  streaming: boolean,
  visibleParts: ReadonlyArray<ChatMessagePart>,
  partIndex: number,
): boolean =>
  streaming &&
  partIndex >= 0 &&
  partIndex === visibleParts.length - 1 &&
  visibleParts[partIndex]?.kind === 'thinking';

/**
 * Resolves whether a thinking block should be expanded:
 * - If the user manually opened or closed this block, honour that override until they toggle it again.
 * - Otherwise, expand only while the model's current activity is this thinking block, and collapse
 *   automatically once the model moves on (tool call, text, new thinking block) or finishes streaming.
 */
export const isThinkingOpen = (
  manualOverrides: Readonly<Record<string, boolean>>,
  msgId: string,
  partId: string,
  isActive: boolean,
): boolean => {
  const key = thinkingPartKey(msgId, partId);
  if (key in manualOverrides) return manualOverrides[key];
  return isActive;
};

export const toggleThinkingOpen = (
  manualOverrides: Readonly<Record<string, boolean>>,
  key: string,
  currentlyOpen: boolean,
): Record<string, boolean> => ({
  ...manualOverrides,
  [key]: !currentlyOpen,
});
