import type { EffortLevel } from '../bindings/steel/internal/agent/models.js';
import {
  dequeueNext,
  enqueueMessage,
  moveQueued,
  removeQueued,
  type QueuedMessage,
} from './messageQueue.ts';

const eq = (actual: unknown, expected: unknown, label: string): void => {
  const a = JSON.stringify(actual);
  const e = JSON.stringify(expected);
  if (a !== e) throw new Error(`${label}: expected ${e}, got ${a}`);
};

const mk = (id: string, text: string): QueuedMessage => ({
  id,
  text,
  ticketIds: [],
  providerId: 'gemini',
  modelId: 'neon',
  modelName: 'Neon',
  effort: 'high' as EffortLevel,
});

// Enqueue preserves FIFO order without mutating input.
let q: QueuedMessage[] = [];
q = enqueueMessage(q, mk('q1', 'first'));
q = enqueueMessage(q, mk('q2', 'second'));
q = enqueueMessage(q, mk('q3', 'third'));
eq(q.map((m) => m.id), ['q1', 'q2', 'q3'], 'FIFO enqueue order');

const earlier = moveQueued(q, 'q2', -1);
eq(dequeueNext(earlier).next === q[1], true, 'promoted item dispatches next with metadata intact');
eq(earlier.map((m) => m.id), ['q2', 'q1', 'q3'], 'move up one slot');
eq(moveQueued(earlier, 'q1', 1).map((m) => m.id), ['q2', 'q3', 'q1'], 'move down one slot');
eq(q.map((m) => m.id), ['q1', 'q2', 'q3'], 'moves preserve input');
eq(moveQueued(q, 'q1', -1) === q, true, 'cannot move above first');
eq(moveQueued(q, 'q3', 1) === q, true, 'cannot move below last');
eq(moveQueued(q, 'missing', 1) === q, true, 'ignore already dispatched message');
const single = q.slice(0, 1);
eq(moveQueued(single, 'q1', 1) === single, true, 'single message cannot move');

// Early-send / remove pulls a specific item out while keeping remaining order intact.
const early = removeQueued(q, 'q2');
eq(early.removed?.id, 'q2', 'removeQueued returns target');
eq(early.rest.map((m) => m.id), ['q1', 'q3'], 'removeQueued preserves order');

// Dequeue pops from the front.
const first = dequeueNext(early.rest);
eq(first.next?.id, 'q1', 'dequeueNext first');
const second = dequeueNext(first.rest);
eq(second.next?.id, 'q3', 'dequeueNext second');
const empty = dequeueNext(second.rest);
eq(empty, { next: null, rest: [] }, 'dequeueNext empty');

// Removing missing id is a no-op.
eq(removeQueued(q, 'missing').removed, null, 'removeQueued missing');
eq(removeQueued(q, 'missing').rest.length, 3, 'removeQueued missing keeps all');

console.log('messageQueue tests passed');
