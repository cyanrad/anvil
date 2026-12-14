import type { EffortLevel } from '../bindings/steel/internal/agent/models.js';
import type { ChatAttachment } from '../bindings/steel/internal/store/models.js';

export interface QueuedMessage {
  id: string;
  text: string;
  ticketIds: string[];
  attachments?: ChatAttachment[];
  providerId: string;
  modelId: string;
  modelName: string;
  effort: EffortLevel;
}

export const enqueueMessage = (
  queue: readonly QueuedMessage[],
  item: QueuedMessage,
): QueuedMessage[] => [...queue, item];

export const moveQueued = (
  queue: QueuedMessage[],
  id: string,
  step: -1 | 1,
): QueuedMessage[] => {
  const from = queue.findIndex((item) => item.id === id);
  const to = from + step;
  if (from < 0 || to < 0 || to >= queue.length) return queue;
  const next = [...queue];
  [next[from], next[to]] = [next[to], next[from]];
  return next;
};

export const dequeueNext = (
  queue: readonly QueuedMessage[],
): { next: QueuedMessage | null; rest: QueuedMessage[] } => {
  if (queue.length === 0) return { next: null, rest: [] };
  const [next, ...rest] = queue;
  return { next, rest };
};

export const removeQueued = (
  queue: readonly QueuedMessage[],
  id: string,
): { removed: QueuedMessage | null; rest: QueuedMessage[] } => {
  let removed: QueuedMessage | null = null;
  const rest: QueuedMessage[] = [];
  for (const item of queue) {
    if (!removed && item.id === id) {
      removed = item;
    } else {
      rest.push(item);
    }
  }
  return { removed, rest };
};
