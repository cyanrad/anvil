import type {
  AgentStreamEvent,
  ChecklistBlock,
  ChecklistItem,
  QuestionBlock,
} from './agentMeta.ts';

export type { ChecklistBlock, ChecklistItem, QuestionBlock };

export interface ChatToolCall {
  stepIndex: number;
  name: string;
  summary: string;
  output: string;
  status: 'running' | 'done';
  durationSeconds?: number;
}

export interface ChatMessagePart {
  id: string;
  kind: 'text' | 'thinking' | 'tool' | 'checklist' | 'question';
  text?: string;
  tool?: ChatToolCall;
  checklist?: ChecklistBlock;
  question?: QuestionBlock;
}

interface StoredPart {
  id?: string;
  kind?: string;
  text?: string;
  tool?: ChatToolCall;
  checklist?: ChecklistBlock;
  question?: QuestionBlock;
}

const parseJSONArray = (raw: string | undefined): unknown[] => {
  if (!raw) return [];
  try {
    const parsed = JSON.parse(raw);
    return Array.isArray(parsed) ? parsed : [];
  } catch {
    return [];
  }
};

const mergeChecklistBlocks = (
  existing: ChecklistBlock,
  incoming: ChecklistBlock,
): ChecklistBlock => {
  const title = incoming.title || existing.title;
  if (!incoming.merge) {
    return {
      title,
      items: incoming.items.map((item) => ({ ...item })),
    };
  }
  const items: ChecklistItem[] = existing.items.map((item) => ({ ...item }));
  for (const item of incoming.items) {
    const matchIdx = items.findIndex(
      (cur) =>
        (item.id && cur.id === item.id) ||
        (!item.id && item.text && cur.text.toLowerCase() === item.text.toLowerCase()),
    );
    if (matchIdx >= 0) {
      items[matchIdx] = {
        ...items[matchIdx],
        text: item.text || items[matchIdx].text,
        activeForm: item.activeForm || items[matchIdx].activeForm,
        status: item.status || items[matchIdx].status,
      };
    } else if (item.text.trim()) {
      items.push({ ...item });
    }
  }
  return { title, items };
};

const finishRunningParts = (parts: ChatMessagePart[]): ChatMessagePart[] =>
  parts.map((p) => {
    if (p.kind === 'tool' && p.tool && p.tool.status !== 'done') {
      return { ...p, tool: { ...p.tool, status: 'done' } };
    }
    if (p.kind === 'question' && p.question && p.question.status === 'pending') {
      return { ...p, question: { ...p.question, status: 'skipped' } };
    }
    return p;
  });

// Applies one live stream event onto an assistant message's ordered parts timeline.
export const applyTimelineEvent = (
  parts: ChatMessagePart[],
  ev: AgentStreamEvent,
): ChatMessagePart[] => {
  switch (ev.kind) {
    case 'thinking':
    case 'text': {
      const delta = ev.delta ?? '';
      if (!delta) return parts;
      const partId = ev.partId?.trim();

      if (partId) {
        const idx = parts.findIndex((p) => p.id === partId);
        if (idx >= 0) {
          const next = [...parts];
          next[idx] = { ...next[idx], text: (next[idx].text ?? '') + delta };
          return next;
        }
        return [...parts, { id: partId, kind: ev.kind, text: delta }];
      }

      const last = parts[parts.length - 1];
      if (last && last.kind === ev.kind) {
        const next = [...parts];
        next[next.length - 1] = { ...last, text: (last.text ?? '') + delta };
        return next;
      }
      return [...parts, { id: `${ev.kind}-${parts.length + 1}`, kind: ev.kind, text: delta }];
    }

    case 'tool_start': {
      const stepIndex = ev.stepIndex ?? 0;
      const id = ev.partId?.trim() || `tool-${stepIndex}`;
      const idx = parts.findIndex((p) => p.kind === 'tool' && p.tool?.stepIndex === stepIndex);
      const tool: ChatToolCall = {
        stepIndex,
        name: ev.toolName || (idx >= 0 ? parts[idx].tool?.name : '') || 'tool',
        summary: ev.toolSummary || (idx >= 0 ? parts[idx].tool?.summary : '') || '',
        output: idx >= 0 ? parts[idx].tool?.output || '' : '',
        status: 'running',
      };
      if (idx >= 0) {
        const next = [...parts];
        next[idx] = { ...next[idx], tool };
        return next;
      }
      return [...parts, { id, kind: 'tool', tool }];
    }

    case 'tool_done': {
      const stepIndex = ev.stepIndex ?? 0;
      const id = ev.partId?.trim() || `tool-${stepIndex}`;
      const idx = parts.findIndex((p) => p.kind === 'tool' && p.tool?.stepIndex === stepIndex);
      const existing = idx >= 0 ? parts[idx].tool : undefined;
      const tool: ChatToolCall = {
        stepIndex,
        name: ev.toolName || existing?.name || 'tool',
        summary: ev.toolSummary || existing?.summary || '',
        output: ev.toolOutput || existing?.output || '',
        status: 'done',
        durationSeconds: ev.durationSeconds ?? existing?.durationSeconds,
      };
      if (idx >= 0) {
        const next = [...parts];
        next[idx] = { ...next[idx], tool };
        return next;
      }
      return [...parts, { id, kind: 'tool', tool }];
    }

    case 'checklist': {
      const incoming = ev.checklist;
      if (!incoming || !Array.isArray(incoming.items) || incoming.items.length === 0) {
        return parts;
      }
      const idx = parts.findIndex((p) => p.kind === 'checklist');
      if (idx >= 0 && parts[idx].checklist) {
        const next = [...parts];
        next[idx] = {
          ...next[idx],
          checklist: mergeChecklistBlocks(parts[idx].checklist!, incoming),
        };
        return next;
      }
      return [
        ...parts,
        {
          id: ev.partId?.trim() || 'checklist',
          kind: 'checklist',
          checklist: {
            title: incoming.title,
            items: incoming.items.map((item) => ({ ...item })),
          },
        },
      ];
    }

    case 'question_request':
    case 'question_resolved': {
      const incoming = ev.question;
      if (!incoming || !incoming.questionId) {
        return parts;
      }
      const id = ev.partId?.trim() || `question-${incoming.questionId}`;
      const idx = parts.findIndex(
        (p) => p.kind === 'question' && p.question?.questionId === incoming.questionId,
      );
      if (idx >= 0 && parts[idx].question) {
        const prev = parts[idx].question!;
        const next = [...parts];
        next[idx] = {
          ...next[idx],
          question: {
            ...prev,
            ...incoming,
            title: incoming.title || prev.title,
            questions: incoming.questions?.length ? incoming.questions : prev.questions,
          },
        };
        return next;
      }
      if (!incoming.questions || incoming.questions.length === 0) {
        return parts;
      }
      return [...parts, { id, kind: 'question', question: { ...incoming } }];
    }

    case 'done': {
      const next = finishRunningParts(parts);
      const fallback = ev.delta?.trim() ? ev.delta : '';
      const hasText = next.some((p) => p.kind === 'text' && (p.text?.trim().length ?? 0) > 0);
      if (!hasText && fallback) {
        return [...next, { id: `final-text-${next.length + 1}`, kind: 'text', text: fallback }];
      }
      return next;
    }

    case 'error':
      return finishRunningParts(parts);

    default:
      return parts;
  }
};

// Rebuilds an assistant message's ordered parts timeline from persisted columns,
// preserving arrival order from parts_json and falling back cleanly for legacy rows.
export const restoreMessageParts = (
  partsJson: string | undefined,
  toolsJson: string | undefined,
  text: string | undefined,
  thinking: string | undefined,
): ChatMessagePart[] => {
  const fromParts = parseJSONArray(partsJson);
  const fromTools = fromParts.length === 0 ? parseJSONArray(toolsJson) : [];
  const rawEntries = fromParts.length > 0 ? fromParts : fromTools;

  const parts: ChatMessagePart[] = [];
  const seenToolSteps = new Set<number>();
  const usedIds = new Set<string>();
  const claimId = (preferred: string | undefined, fallback: string): string => {
    const base = preferred?.trim() || fallback;
    let candidate = base;
    let n = 2;
    while (usedIds.has(candidate)) {
      candidate = `${base}-${n++}`;
    }
    usedIds.add(candidate);
    return candidate;
  };

  let hasStructuredParts = fromParts.length > 0;
  for (let i = 0; i < rawEntries.length; i++) {
    const entry = rawEntries[i];
    if (!entry || typeof entry !== 'object') continue;
    const sp = entry as StoredPart;

    if (sp.kind === 'text' || sp.kind === 'thinking') {
      hasStructuredParts = true;
      if (!sp.text || !sp.text.trim()) continue;
      parts.push({
        id: claimId(sp.id, `${sp.kind}-${i}`),
        kind: sp.kind,
        text: sp.text,
      });
    } else if (sp.kind === 'tool') {
      hasStructuredParts = true;
      if (!sp.tool || typeof sp.tool.stepIndex !== 'number') continue;
      if (seenToolSteps.has(sp.tool.stepIndex)) continue;
      seenToolSteps.add(sp.tool.stepIndex);
      parts.push({
        id: claimId(sp.id, `tool-${sp.tool.stepIndex}`),
        kind: 'tool',
        tool: sp.tool,
      });
    } else if (sp.kind === 'checklist') {
      hasStructuredParts = true;
      if (!sp.checklist || !Array.isArray(sp.checklist.items) || sp.checklist.items.length === 0) {
        continue;
      }
      parts.push({
        id: claimId(sp.id, 'checklist'),
        kind: 'checklist',
        checklist: sp.checklist,
      });
    } else if (sp.kind === 'question') {
      hasStructuredParts = true;
      if (!sp.question || !Array.isArray(sp.question.questions) || sp.question.questions.length === 0) {
        continue;
      }
      parts.push({
        id: claimId(sp.id, `question-${sp.question.questionId || i}`),
        kind: 'question',
        question: sp.question,
      });
    } else if (sp.kind === undefined) {
      const legacyTool = entry as ChatToolCall;
      if (typeof legacyTool.stepIndex !== 'number' || seenToolSteps.has(legacyTool.stepIndex)) {
        continue;
      }
      seenToolSteps.add(legacyTool.stepIndex);
      parts.push({
        id: claimId(undefined, `tool-${legacyTool.stepIndex}`),
        kind: 'tool',
        tool: legacyTool,
      });
    }
  }

  // Legacy rows stored thinking/text outside parts_json.
  const hasThinking = parts.some((p) => p.kind === 'thinking' && p.text?.trim());
  if (!hasThinking && thinking?.trim()) {
    parts.unshift({
      id: claimId(undefined, 'legacy-thinking'),
      kind: 'thinking',
      text: thinking,
    });
  }

  const hasText = parts.some((p) => p.kind === 'text' && p.text?.trim());
  if ((!hasStructuredParts || !hasText) && text?.trim()) {
    parts.push({
      id: claimId(undefined, 'legacy-text'),
      kind: 'text',
      text,
    });
  }

  return parts;
};
