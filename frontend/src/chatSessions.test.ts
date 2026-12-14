import type { EffortLevel } from '../bindings/steel/internal/agent/models.js';
import type { Ticket, TicketStatus } from '../bindings/steel/internal/store/models.js';
import {
  applyEventToSession,
  dismissApprovalInSessions,
  findSessionKeyForEvent,
  isSessionStreaming,
  mergeReferencedTickets,
  runningChatIds,
  shouldCancelOnCtrlC,
  shouldNavigateHomeOnCtrlH,
  shouldNavigateProjectsOnCtrlP,
  shouldNavigateTasksOnCtrlT,
  shouldStartChatOnCtrlN,
  type ChatSession,
} from './chatSessions.ts';

const eq = (actual: unknown, expected: unknown, label: string): void => {
  const a = JSON.stringify(actual);
  const e = JSON.stringify(expected);
  if (a !== e) throw new Error(`${label}: expected ${e}, got ${a}`);
};

const mkSession = (overrides: Partial<ChatSession>): ChatSession => ({
  chatId: 'chat-a',
  projectId: 'proj-1',
  conversationId: '',
  providerId: 'gemini',
  modelId: 'neon',
  effort: 'high' as EffortLevel,
  messages: [{ id: 'a1', role: 'assistant', text: '', parts: [], streaming: true }],
  pendingApprovals: [],
  referencedTickets: [],
  activeRunId: 'run-a',
  activeAssistantMsgId: 'a1',
  starting: false,
  pendingEvents: [],
  messageQueue: [],
  pendingEarlySend: null,
  ...overrides,
});

// Two concurrent sessions receive events independently with zero cross-talk.
let sessions: Record<string, ChatSession> = {
  'chat-a': mkSession({ chatId: 'chat-a', activeRunId: 'run-a', activeAssistantMsgId: 'a1' }),
  'chat-b': mkSession({
    chatId: 'chat-b',
    projectId: 'proj-2',
    activeRunId: 'run-b',
    activeAssistantMsgId: 'b1',
    messages: [{ id: 'b1', role: 'assistant', text: '', parts: [], streaming: true }],
  }),
};

eq(runningChatIds(sessions).sort(), ['chat-a', 'chat-b'], 'both chats reported running');

const keyA = findSessionKeyForEvent(sessions, { runId: 'run-a', kind: 'text', delta: 'hello A' });
const keyB = findSessionKeyForEvent(sessions, { runId: 'run-b', kind: 'text', delta: 'hello B' });
eq(keyA, 'chat-a', 'event routes to chat-a');
eq(keyB, 'chat-b', 'event routes to chat-b');

sessions['chat-a'] = applyEventToSession(sessions['chat-a'], {
  runId: 'run-a',
  kind: 'text',
  partId: 'p1',
  delta: 'hello A',
}).session;
sessions['chat-b'] = applyEventToSession(sessions['chat-b'], {
  runId: 'run-b',
  kind: 'text',
  partId: 'p1',
  delta: 'hello B',
}).session;

eq(sessions['chat-a'].messages[0].text, 'hello A', 'chat-a text updated');
eq(sessions['chat-b'].messages[0].text, 'hello B', 'chat-b text updated');

// Image events use the same run routing and terminal lifecycle as streamed text.
const generating = applyEventToSession(mkSession({}), { runId: 'run-a', kind: 'image_generation' }).session;
eq(generating.messages[0].generatingImage, true, 'show placeholder while generating');
const images = [{ id: 'preview', name: 'art.png', fileName: 'art.png', mimeType: 'image/png', url: '/chat-assets/proj-1/art.png' }];
eq(applyEventToSession(generating, {
  runId: 'run-b', kind: 'image_generation', images,
}).session.messages[0].attachments, undefined, 'ignore another run’s image');
const rendered = applyEventToSession(generating, { runId: 'run-a', kind: 'image_generation', images }).session;
eq(rendered.messages[0].generatingImage, false, 'preview replaces placeholder before turn finishes');
const secondImage = applyEventToSession(rendered, { runId: 'run-a', kind: 'image_generation' }).session;
eq(secondImage.messages[0].attachments, images, 'keep earlier images visible during another generation');
eq(secondImage.messages[0].generatingImage, true, 'second generation adds another loading slot');
eq(applyEventToSession(rendered, {
  runId: 'run-a', kind: 'done', delta: 'Saved.',
}).session.messages[0].attachments, images, 'final text preserves the preview');
for (const kind of ['done', 'error'] as const) {
  const ended = applyEventToSession(generating, { runId: 'run-a', kind, error: 'Stopped' });
  eq(ended.session.messages[0].generatingImage, false, `stop placeholder on ${kind} without an image`);
}

// Background chat auto-dequeues its next queued message when done.
sessions['chat-a'] = {
  ...sessions['chat-a'],
  messageQueue: [
    {
      id: 'q1',
      text: 'follow-up in A',
      ticketIds: [],
      providerId: 'claude',
      modelId: 'opus',
      modelName: 'Opus',
      effort: 'high' as EffortLevel,
    },
  ],
};

const doneA = applyEventToSession(sessions['chat-a'], {
  runId: 'run-a',
  kind: 'done',
  conversationId: 'conv-a',
  delta: 'hello A',
});
sessions['chat-a'] = doneA.session;
eq(doneA.finished, true, 'chat-a finished');
eq(doneA.nextDispatch?.id, 'q1', 'chat-a dequeues queued follow-up');
eq(sessions['chat-a'].conversationId, 'conv-a', 'chat-a preserves conversationId');
eq(isSessionStreaming(sessions['chat-a']), false, 'chat-a no longer streaming after done');
eq(runningChatIds(sessions), ['chat-b'], 'chat-b still running while chat-a finished');

// Non-blocking approval attaches to the session, deduplicates identical requests, and disappears once dismissed.
sessions['chat-b'] = applyEventToSession(sessions['chat-b'], {
  runId: 'run-b',
  chatId: 'chat-b',
  kind: 'approval_request',
  approvalId: 'app-9',
  action: 'move',
  ticketId: 't1',
  ticketTitle: 'Ship it',
  targetStatus: 'done',
}).session;
eq(sessions['chat-b'].pendingApprovals.length, 1, 'approval attached to chat-b');
sessions = dismissApprovalInSessions(sessions, 'app-9');
eq(sessions['chat-b'].pendingApprovals.length, 0, 'approval dismissed on answer');

// Tool approvals need a tool instead of a ticket and dedupe per tool.
const toolRequest = (approvalId: string, tool?: string) =>
  applyEventToSession(sessions['chat-b'], {
    runId: 'run-b',
    chatId: 'chat-b',
    kind: 'approval_request',
    approvalId,
    action: 'tool',
    tool,
    reason: 'Minimize Explorer',
  }).session;
eq(toolRequest('tool-0').pendingApprovals.length, 0, 'tool approval without a tool is ignored');
sessions['chat-b'] = toolRequest('tool-1', 'computer');
sessions['chat-b'] = toolRequest('tool-2', 'computer');
sessions['chat-b'] = toolRequest('tool-3', 'image');
eq(
  sessions['chat-b'].pendingApprovals.map((a) => [a.approvalId, a.action, a.tool, a.reason, a.ticketTitle]),
  [
    ['tool-2', 'tool', 'computer', 'Minimize Explorer', ''],
    ['tool-3', 'tool', 'image', 'Minimize Explorer', ''],
  ],
  'tool approvals attach once per tool',
);
sessions = dismissApprovalInSessions(dismissApprovalInSessions(sessions, 'tool-2'), 'tool-3');

// Early event for a starting session buffers until activeRunId resolves.
sessions['pending-1'] = mkSession({
  chatId: '',
  activeRunId: null,
  starting: true,
  activeAssistantMsgId: 'p-msg',
});
const pendingKey = findSessionKeyForEvent(sessions, { runId: 'run-c', kind: 'init', conversationId: 'conv-c' });
eq(pendingKey, 'pending-1', 'early event matched to starting session');
sessions['pending-1'] = applyEventToSession(sessions['pending-1'], {
  runId: 'run-c',
  kind: 'init',
  conversationId: 'conv-c',
}).session;
eq(sessions['pending-1'].pendingEvents.length, 1, 'early event buffered on starting session');

// mergeReferencedTickets deduplicates by id, updates status in place, and preserves order.
const t1 = { id: 't1', title: 'First', status: 'todo' as TicketStatus } as Ticket;
const t2 = { id: 't2', title: 'Second', status: 'in_progress' as TicketStatus } as Ticket;
const t1Done = { id: 't1', title: 'First', status: 'done' as TicketStatus } as Ticket;
const merged = mergeReferencedTickets([t1], [t1Done, t2]);
eq(
  merged.map((t) => `${t.id}:${t.status}`),
  ['t1:done', 't2:in_progress'],
  'referenced tickets merged in place without duplicates',
);

// Stopped empty turn preserves 'Stopped' even when steered early so it never looks blank.
{
  const steeredEmpty = mkSession({
    chatId: 'chat-s',
    activeRunId: 'run-s',
    activeAssistantMsgId: 's1',
    stopRequested: true,
    messages: [{ id: 's1', role: 'assistant', text: '', parts: [], streaming: true }],
    pendingEarlySend: {
      id: 'q-steer',
      text: 'new prompt',
      ticketIds: [],
      providerId: 'cursor',
      modelId: 'neon',
      modelName: 'Neon',
      effort: 'high' as EffortLevel,
    },
  });
  const res = applyEventToSession(steeredEmpty, {
    runId: 'run-s',
    kind: 'error',
    error: 'Stopped',
  });
  eq(res.finished, true, 'stopped turn finishes');
  eq(res.session.messages[0].streaming, false, 'stopped turn clears streaming');
  eq(res.session.messages[0].error, 'Stopped', 'empty steered turn retains Stopped status');
  eq(res.session.stopRequested, false, 'stopRequested cleared on finish');
  eq(res.nextDispatch?.id, 'q-steer', 'steered prompt still dispatches');
}

// 5. Ctrl+C cancels active run only on Home view with no text selected.
{
  const base = {
    active: true,
    streaming: true,
    modalOpen: false,
    hasTextSelection: false,
    ctrlKey: true,
    metaKey: false,
    altKey: false,
    shiftKey: false,
    key: 'c',
    repeat: false,
  };
  eq(shouldCancelOnCtrlC(base), true, 'Ctrl+C cancels streaming run on Home with no selection');
  eq(shouldCancelOnCtrlC({ ...base, key: 'C' }), true, 'handles uppercase C');
  eq(shouldCancelOnCtrlC({ ...base, hasTextSelection: true }), false, 'preserves normal Ctrl+C copy when text is selected');
  eq(shouldCancelOnCtrlC({ ...base, active: false }), false, 'ignored when Home tab is hidden');
  eq(shouldCancelOnCtrlC({ ...base, streaming: false }), false, 'ignored when agent is not running');
  eq(shouldCancelOnCtrlC({ ...base, modalOpen: true }), false, 'ignored when task modal is open');
  eq(shouldCancelOnCtrlC({ ...base, shiftKey: true }), false, 'ignored for Ctrl+Shift+C');
  eq(shouldCancelOnCtrlC({ ...base, repeat: true }), false, 'ignored on key repeat');
}

// 6. Ctrl+H navigates to the Home screen globally unless a blocking modal is open.
{
  const base = {
    modalOpen: false,
    ctrlKey: true,
    metaKey: false,
    altKey: false,
    shiftKey: false,
    key: 'h',
    repeat: false,
  };
  eq(shouldNavigateHomeOnCtrlH(base), true, 'Ctrl+H navigates home');
  eq(shouldNavigateHomeOnCtrlH({ ...base, key: 'H' }), true, 'handles uppercase H');
  eq(shouldNavigateHomeOnCtrlH({ ...base, ctrlKey: false, metaKey: true }), true, 'handles Cmd+H');
  eq(shouldNavigateHomeOnCtrlH({ ...base, modalOpen: true }), false, 'ignored when modal is open');
  eq(shouldNavigateHomeOnCtrlH({ ...base, shiftKey: true }), false, 'ignored for Ctrl+Shift+H');
  eq(shouldNavigateHomeOnCtrlH({ ...base, altKey: true }), false, 'ignored for Ctrl+Alt+H');
  eq(shouldNavigateHomeOnCtrlH({ ...base, repeat: true }), false, 'ignored on key repeat');
  eq(shouldNavigateHomeOnCtrlH({ ...base, key: 'g' }), false, 'ignored for other keys');
}

// 7. Ctrl+T navigates to the Tasks (tickets) screen globally unless a blocking modal is open.
{
  const base = {
    modalOpen: false,
    ctrlKey: true,
    metaKey: false,
    altKey: false,
    shiftKey: false,
    key: 't',
    repeat: false,
  };
  eq(shouldNavigateTasksOnCtrlT(base), true, 'Ctrl+T navigates to tasks');
  eq(shouldNavigateTasksOnCtrlT({ ...base, key: 'T' }), true, 'handles uppercase T');
  eq(shouldNavigateTasksOnCtrlT({ ...base, ctrlKey: false, metaKey: true }), true, 'handles Cmd+T');
  eq(shouldNavigateTasksOnCtrlT({ ...base, modalOpen: true }), false, 'ignored when modal is open');
  eq(shouldNavigateTasksOnCtrlT({ ...base, shiftKey: true }), false, 'ignored for Ctrl+Shift+T');
  eq(shouldNavigateTasksOnCtrlT({ ...base, altKey: true }), false, 'ignored for Ctrl+Alt+T');
  eq(shouldNavigateTasksOnCtrlT({ ...base, repeat: true }), false, 'ignored on key repeat');
  eq(shouldNavigateTasksOnCtrlT({ ...base, key: 'h' }), false, 'ignored for other keys');
}

// 8. Ctrl+P navigates to the Projects screen globally unless a blocking modal is open.
{
  const base = {
    modalOpen: false,
    ctrlKey: true,
    metaKey: false,
    altKey: false,
    shiftKey: false,
    key: 'p',
    repeat: false,
  };
  eq(shouldNavigateProjectsOnCtrlP(base), true, 'Ctrl+P navigates to projects');
  eq(shouldNavigateProjectsOnCtrlP({ ...base, key: 'P' }), true, 'handles uppercase P');
  eq(shouldNavigateProjectsOnCtrlP({ ...base, ctrlKey: false, metaKey: true }), true, 'handles Cmd+P');
  eq(shouldNavigateProjectsOnCtrlP({ ...base, modalOpen: true }), false, 'ignored when modal is open');
  eq(shouldNavigateProjectsOnCtrlP({ ...base, shiftKey: true }), false, 'ignored for Ctrl+Shift+P');
  eq(shouldNavigateProjectsOnCtrlP({ ...base, altKey: true }), false, 'ignored for Ctrl+Alt+P');
  eq(shouldNavigateProjectsOnCtrlP({ ...base, repeat: true }), false, 'ignored on key repeat');
  eq(shouldNavigateProjectsOnCtrlP({ ...base, key: 't' }), false, 'ignored for other keys');
}

// 9. Ctrl+N opens a fresh chat without taking over local creation shortcuts.
{
  const base = {
    modalOpen: false, ctrlKey: true, metaKey: false, altKey: false, shiftKey: false, key: 'n', repeat: false,
  };
  for (const view of ['home', 'git', 'settings']) {
    eq(shouldStartChatOnCtrlN(base, view), true, `Ctrl+N starts a chat from ${view}`);
  }
  for (const view of ['tasks', 'projects']) {
    eq(shouldStartChatOnCtrlN(base, view), false, `Ctrl+N stays local in ${view}`);
  }
  eq(shouldStartChatOnCtrlN({ ...base, ctrlKey: false, metaKey: true, key: 'N' }, 'home'), true, 'Cmd+N');
  for (const override of [
    { ctrlKey: false }, { altKey: true }, { shiftKey: true }, { repeat: true }, { modalOpen: true }, { key: 'h' },
  ]) {
    eq(shouldStartChatOnCtrlN({ ...base, ...override }, 'home'), false, `ignore ${JSON.stringify(override)}`);
  }
}

console.log('chatSessions tests passed');
