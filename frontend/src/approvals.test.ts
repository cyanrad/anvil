import {
  approvalHeading,
  approvalTitle,
  approvalsFromPending,
  normalizeApprovalAction,
  sameApprovalRequest,
  toolContinuationPrompt,
} from './approvals.ts';
import { splitHashToolSegments } from './toolMentions.ts';

const eq = (actual: unknown, expected: unknown, label: string): void => {
  const a = JSON.stringify(actual);
  const e = JSON.stringify(expected);
  if (a !== e) throw new Error(`${label}: expected ${e}, got ${a}`);
};

// Headings and titles cover ticket and tool approvals.
eq(approvalHeading({ action: 'move', targetStatus: 'in_progress' }), 'MOVE TO IN PROGRESS?', 'move heading');
eq(approvalHeading({ action: 'move' }), 'APPROVE TICKET?', 'move heading without status');
eq(approvalHeading({ action: 'delete' }), 'DELETE TICKET?', 'delete heading');
eq(approvalHeading({ action: 'tool', tool: 'computer' }), 'ENABLE #COMPUTER?', 'computer heading');
eq(approvalHeading({ action: 'tool', tool: 'image' }), 'ENABLE #IMAGE?', 'image heading');
eq(approvalTitle({ action: 'move', ticketTitle: 'Ship it' }), 'Ship it', 'ticket title');
eq(approvalTitle({ action: 'delete' }), 'Ticket', 'ticket title fallback');
eq(approvalTitle({ action: 'tool', tool: 'computer', reason: ' Minimize Explorer ' }), 'Minimize Explorer', 'tool reason');
eq(
  approvalTitle({ action: 'tool', tool: 'image', reason: '' }),
  'Generate an image from a description',
  'tool title falls back to the tool description',
);

eq(['move', 'delete', 'tool', '', undefined, 'other'].map(normalizeApprovalAction), ['move', 'delete', 'tool', 'move', 'move', 'move'], 'normalize');

eq(sameApprovalRequest({ action: 'tool', tool: 'image' }, { action: 'tool', tool: 'image', ticketId: '' }), true, 'same tool');
eq(sameApprovalRequest({ action: 'tool', tool: 'image' }, { action: 'tool', tool: 'computer' }), false, 'different tool');
eq(
  sameApprovalRequest({ action: 'move', ticketId: 't', targetStatus: 'done' }, { action: 'move', ticketId: 't', targetStatus: undefined }),
  false,
  'different target status',
);

eq(
  approvalsFromPending([
    {
      id: 'a1', chatId: 'c', messageId: '', action: 'tool', ticketId: '', ticketTitle: '', targetStatus: '',
      tool: 'computer', reason: 'Minimize Explorer', createdAt: '',
    },
    {
      id: 'a2', chatId: 'c', messageId: '', action: 'move', ticketId: 't', ticketTitle: 'Ship', targetStatus: 'done',
      tool: '', reason: '', createdAt: '',
    },
  ]),
  [
    { approvalId: 'a1', action: 'tool', ticketId: '', ticketTitle: '', tool: 'computer', reason: 'Minimize Explorer' },
    { approvalId: 'a2', action: 'move', ticketId: 't', ticketTitle: 'Ship', targetStatus: 'done' },
  ],
  'pending approvals map to chat approvals',
);
eq(approvalsFromPending(null), [], 'null pending approvals');

// The continuation prompt must carry the # token the backend detects, rendered as a tool pill.
for (const [key, token] of [['computer', '#Computer'], ['image', '#Image']] as const) {
  const prompt = toolContinuationPrompt(key) ?? '';
  const tools = splitHashToolSegments(prompt).filter((s) => s.kind === 'tool');
  eq(tools.map((s) => (s.kind === 'tool' ? s.tool.token : '')), [token], `${key} continuation token`);
}
eq(
  toolContinuationPrompt('computer', ' Minimize the File\nExplorer window. '),
  '#Computer Allowed. Minimize the File Explorer window.',
  'continuation restates the reason',
);
eq(toolContinuationPrompt('image'), '#Image Allowed. Go ahead with my previous request.', 'continuation without a reason');
eq(toolContinuationPrompt('browser'), null, 'unknown tool has no continuation');
eq(toolContinuationPrompt(undefined), null, 'missing tool has no continuation');

console.log('approvals tests passed');
