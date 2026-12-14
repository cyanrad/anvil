import type { PendingApproval } from '../bindings/steel/internal/store/models.js';
import { COMPUTER_USE_TOOL, IMAGE_TOOL, type HashToolOption } from './toolMentions.ts';

/** Ticket moves/deletes, or enabling a # capability tool the agent asked for. */
export type ApprovalAction = 'move' | 'delete' | 'tool';

export interface ChatApproval {
  approvalId: string;
  action: ApprovalAction;
  ticketId: string;
  ticketTitle: string;
  targetStatus?: string;
  /** Tool approvals: backend tool key ("computer" | "image"). */
  tool?: string;
  /** Tool approvals: the agent's one-line reason. */
  reason?: string;
}

// Accepts chat approvals and approval notifications alike.
type ApprovalLike = { action?: string; ticketTitle?: string; targetStatus?: string; tool?: string; reason?: string };

// Keys match the backend's request_tool enum.
const REQUESTABLE_TOOLS: Record<string, HashToolOption> = {
  computer: COMPUTER_USE_TOOL,
  image: IMAGE_TOOL,
};

export const requestableTool = (key: string | undefined): HashToolOption | undefined =>
  key ? REQUESTABLE_TOOLS[key] : undefined;

export const normalizeApprovalAction = (raw: string | undefined): ApprovalAction =>
  raw === 'delete' || raw === 'tool' ? raw : 'move';

export const approvalHeading = (a: ApprovalLike): string => {
  if (a.action === 'tool') {
    const token = requestableTool(a.tool)?.token ?? '#Tool';
    return `ENABLE ${token.toUpperCase()}?`;
  }
  if (a.action === 'delete') return 'DELETE TICKET?';
  const status = (a.targetStatus ?? '').replace('_', ' ').toUpperCase();
  return status ? `MOVE TO ${status}?` : 'APPROVE TICKET?';
};

export const approvalTitle = (a: ApprovalLike): string => {
  if (a.action !== 'tool') return a.ticketTitle || 'Ticket';
  return a.reason?.trim() || requestableTool(a.tool)?.description || 'The agent needs a tool';
};

/** Two approvals are interchangeable when they ask for the same thing (mirrors Store.CreatePendingApproval). */
type ApprovalRequestKey = { action?: string; ticketId?: string; targetStatus?: string; tool?: string };

export const sameApprovalRequest = (a: ApprovalRequestKey, b: ApprovalRequestKey): boolean =>
  a.action === b.action &&
  (a.ticketId ?? '') === (b.ticketId ?? '') &&
  (a.targetStatus ?? '') === (b.targetStatus ?? '') &&
  (a.tool ?? '') === (b.tool ?? '');

export const approvalsFromPending = (list: readonly PendingApproval[] | null | undefined): ChatApproval[] =>
  (list ?? []).map((a) => ({
    approvalId: a.id,
    action: normalizeApprovalAction(a.action),
    ticketId: a.ticketId,
    ticketTitle: a.ticketTitle,
    targetStatus: a.targetStatus || undefined,
    tool: a.tool || undefined,
    reason: a.reason || undefined,
  }));

/**
 * Follow-up prompt sent after the user allows a tool, so the agent resumes the request with it enabled.
 * It restates the agent's reason so the chat title and thread outline describe the real task.
 */
export const toolContinuationPrompt = (toolKey: string | undefined, reason?: string): string | null => {
  const tool = requestableTool(toolKey);
  if (!tool) return null;
  const task = (reason ?? '').replace(/\s+/g, ' ').trim().replace(/[.!]+$/, '');
  return `${tool.token} Allowed. ${task ? `${task}.` : 'Go ahead with my previous request.'}`;
};
