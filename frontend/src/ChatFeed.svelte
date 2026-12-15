<script lang="ts">
  import IconButton from './IconButton.svelte';
  import { onDestroy, onMount, tick } from 'svelte';
  import {
    EffortLevel,
    type ProviderOption,
    type QuestionAnswerInput,
  } from '../bindings/steel/internal/agent/models.js';
  import {
    ReadChatAttachmentTable,
    ReadProjectTable,
  } from '../bindings/steel/internal/store/store.js';
  import type {
    ChatAttachment,
    ModelConfig,
    Ticket,
  } from '../bindings/steel/internal/store/models.js';
  import AgentSelector from './AgentSelector.svelte';
  import DataTableViewer from './DataTableViewer.svelte';
  import {
    detectTabularFormatFromPath,
    extractXlsxPathFromSummary,
    isTabularAttachment,
    normalizeBackendTableData,
    parseToolTabularOutput,
    splitMarkdownSegments,
    type TabularDataset,
  } from './tabular.js';
  import { effortMeta, providerMeta } from './agentMeta.js';
  import { approvalHeading, approvalTitle, type ChatApproval } from './approvals.js';
  import { extractAssistantCopyText } from './chatActions.js';
  import { resolveAutoStickOnScroll } from './chatScroll.js';
  import type { ChatMessagePart, ChatToolCall } from './chatTimeline.js';
  import {
    checklistPartKey,
    checklistProgress,
    getActiveChecklistItem,
    isChecklistOpen,
    partitionChecklistParts,
    toggleChecklistOpen,
  } from './checklistState.js';
  import FindBar from './FindBar.svelte';
  import GeneratedImage from './GeneratedImage.svelte';
  import ModelViewer from './ModelViewer.svelte';
  import { renderMarkdown } from './markdown.js';
  import { splitUserTicketMentions } from './promptSerialize.js';
  import QuestionCard from './QuestionCard.svelte';
  import { STATUS_COLUMNS } from './taskMeta.js';
  import {
    MAX_SEARCH_MATCHES,
    extractSelectionQuery,
    findTextMatches,
    mapMatchToSegments,
    stepMatchIndex,
    type TextSegment,
  } from './textSearch.js';
  import {
    isThinkingOpen,
    isThinkingPartActive,
    thinkingPartKey,
    toggleThinkingOpen,
  } from './thinkingState.js';
  import {
    formatDisplayToolName,
    groupDisplayParts,
    type CategoryToolGroup,
  } from './toolGroups.js';
  import { findActiveOutlineId } from './threadOutline.js';

  export type { ChatMessagePart, ChatToolCall };

  export interface EditModelSelection {
    providerId: string;
    modelId: string;
    effort: EffortLevel;
  }

  export interface ChatMessage {
    id: string;
    persistedId?: string;
    role: 'user' | 'assistant';
    text: string;
    summary?: string;
    attachments?: ChatAttachment[];
    generatingImage?: boolean;
    parts?: ChatMessagePart[];
    providerId?: string;
    modelName?: string;
    effort?: string;
    streaming?: boolean;
    durationSeconds?: number;
    error?: string;
  }

  const getVisibleParts = (msg: ChatMessage): ChatMessagePart[] => {
    const raw = msg.parts ?? [];
    if (raw.length > 0) {
      return raw.filter((p) => {
        if (p.kind === 'tool') return Boolean(p.tool);
        if (p.kind === 'checklist') return Boolean(p.checklist && p.checklist.items.length > 0);
        if (p.kind === 'question') return Boolean(p.question && p.question.questions.length > 0);
        return (p.text?.trim().length ?? 0) > 0;
      });
    }
    return msg.text.trim().length > 0 ? [{ id: 'text', kind: 'text', text: msg.text }] : [];
  };

  let {
    sessionKey = '',
    scrollResetNonce = 0,
    projectId = '',
    workDir = '',
    messages,
    approvals = [],
    tickets = [],
    providers = [],
    providerId = 'gemini',
    modelId = 'neon',
    effort = EffortLevel.EffortHigh,
    modelConfig = null,
    streaming = false,
    onResolveApproval,
    onAnswerQuestion,
    onInspectTicket,
    onPreviewImage,
    onEditUserMessage,
    onBranchMessage,
    onActiveUserMessageChange,
  }: {
    sessionKey?: string;
    scrollResetNonce?: number;
    projectId?: string;
    workDir?: string;
    messages: ChatMessage[];
    approvals?: ChatApproval[];
    tickets?: Ticket[];
    providers?: ProviderOption[];
    providerId?: string;
    modelId?: string;
    effort?: EffortLevel;
    modelConfig?: ModelConfig | null;
    streaming?: boolean;
    onResolveApproval?: (approvalId: string, approved: boolean) => void;
    onAnswerQuestion?: (input: QuestionAnswerInput) => void;
    onInspectTicket?: (ticket: Ticket) => void;
    onPreviewImage: (attachment: ChatAttachment) => void;
    onBranchMessage?: (messageId: string) => Promise<void>;
    onEditUserMessage?: (
      messageIndex: number,
      nextText: string,
      selection?: EditModelSelection,
    ) => void | Promise<void>;
    onActiveUserMessageChange?: (messageId: string | null) => void;
  } = $props();

  const statusMeta = (status: string) =>
    STATUS_COLUMNS.find((c) => c.value === status) ?? STATUS_COLUMNS[0];

  let scrollEl: HTMLDivElement | undefined = $state();
  let contentEl: HTMLDivElement | undefined = $state();
  let autoStick = $state(true);
  let switchingThread = false;
  let jumpingToBottom = false;
  let jumpingToMessage = false;
  let jumpScrollTimer: ReturnType<typeof setTimeout> | undefined;
  let lastScrollTop = 0;
  let switchSeq = 0;
  let tableModal = $state<{
    title: string;
    loading: boolean;
    error: string;
    data: TabularDataset | null;
  } | null>(null);
  let tableModalBackdropDown = false;
  let thinkingOpen = $state<Record<string, boolean>>({});
  let toolOpen = $state<Record<string, boolean>>({});
  let toolGroupOpen = $state<Record<string, boolean>>({});
  let checklistOpen = $state<Record<string, boolean>>({});
  let copiedMap = $state<Record<string, boolean>>({});
  let editingMsgId = $state<string | null>(null);
  let editingDraft = $state('');
  let editingWidthPx = $state(0);
  let editProviderId = $state('gemini');
  let editModelId = $state('neon');
  let editEffort = $state<EffortLevel>(EffortLevel.EffortHigh);
  let editSelectorDropDown = $state(false);
  let editTextareaEl: HTMLTextAreaElement | undefined = $state();
  let highlightedMsgId = $state<string | null>(null);
  let highlightTimer: ReturnType<typeof setTimeout> | undefined;
  let scrollSpyRaf = 0;
  let lastReportedActiveMsgId: string | null = null;

  // Thread-level Ctrl+F search state (uses CSS Custom Highlight API so Svelte DOM stays untouched).
  let findOpen = $state(false);
  let findQuery = $state('');
  let findCaseSensitive = $state(false);
  let findMatchCount = $state(0);
  let findActiveIndex = $state(-1);
  let findBarRef: ReturnType<typeof FindBar> | undefined = $state();
  let findRanges: Range[] = [];
  let findSeq = 0;

  const SEARCH_BLOCK_SELECTOR =
    '.user-text, .assistant-body, .dtv-table, .thinking-body, .tool-output, .tool-summary, .checklist-text, .assistant-error';

  const clearThreadHighlights = (): void => {
    findRanges = [];
    if (typeof CSS !== 'undefined' && 'highlights' in CSS) {
      CSS.highlights.delete('chat-find');
      CSS.highlights.delete('chat-find-active');
    }
  };

  const paintThreadHighlights = (ranges: Range[], activeIdx: number): void => {
    if (typeof CSS === 'undefined' || !('highlights' in CSS) || typeof Highlight === 'undefined') {
      return;
    }
    if (ranges.length === 0) {
      CSS.highlights.delete('chat-find');
      CSS.highlights.delete('chat-find-active');
      return;
    }
    CSS.highlights.set('chat-find', new Highlight(...ranges));
    if (activeIdx >= 0 && activeIdx < ranges.length) {
      CSS.highlights.set('chat-find-active', new Highlight(ranges[activeIdx]));
    } else {
      CSS.highlights.delete('chat-find-active');
    }
  };

  const endProgrammaticTargetScroll = (): void => {
    jumpingToMessage = false;
    if (jumpScrollTimer) {
      clearTimeout(jumpScrollTimer);
      jumpScrollTimer = undefined;
    }
    if (scrollEl) {
      lastScrollTop = scrollEl.scrollTop;
    }
  };

  const beginProgrammaticTargetScroll = (): void => {
    if (!scrollEl) return;
    switchSeq += 1;
    switchingThread = false;
    autoStick = false;
    jumpingToBottom = false;
    jumpingToMessage = true;
    if (jumpScrollTimer) clearTimeout(jumpScrollTimer);
    const el = scrollEl;
    const onEnd = () => {
      el.removeEventListener('scrollend', onEnd);
      endProgrammaticTargetScroll();
    };
    el.addEventListener('scrollend', onEnd, { once: true });
    jumpScrollTimer = setTimeout(() => {
      el.removeEventListener('scrollend', onEnd);
      endProgrammaticTargetScroll();
    }, 750);
  };

  const scrollRangeIntoView = (range: Range, smooth = true): void => {
    if (!scrollEl) return;
    const rangeRect = range.getBoundingClientRect();
    if (rangeRect.width === 0 && rangeRect.height === 0) return;
    const containerRect = scrollEl.getBoundingClientRect();
    const targetTop =
      scrollEl.scrollTop +
      (rangeRect.top - containerRect.top) -
      containerRect.height / 2 +
      rangeRect.height / 2;
    beginProgrammaticTargetScroll();
    scrollEl.scrollTo({
      top: Math.max(0, targetTop),
      behavior: smooth ? 'smooth' : 'auto',
    });
  };

  const collectThreadSearchRanges = (query: string, caseSensitive: boolean): Range[] => {
    if (!contentEl || !query) return [];
    const blocks = contentEl.querySelectorAll<HTMLElement>(SEARCH_BLOCK_SELECTOR);
    const ranges: Range[] = [];
    let remaining = MAX_SEARCH_MATCHES;

    for (const block of blocks) {
      if (remaining <= 0) break;
      if (block.offsetParent === null) continue;

      const segments: TextSegment<Text>[] = [];
      let combined = '';
      const walker = document.createTreeWalker(block, NodeFilter.SHOW_TEXT, {
        acceptNode(node) {
          const parent = node.parentElement;
          if (!parent) return NodeFilter.FILTER_REJECT;
          if (parent.closest('.code-copy-btn, .msg-actions, [aria-hidden="true"]')) {
            return NodeFilter.FILTER_REJECT;
          }
          return node.nodeValue ? NodeFilter.FILTER_ACCEPT : NodeFilter.FILTER_SKIP;
        },
      });

      let current = walker.nextNode();
      while (current) {
        const textNode = current as Text;
        const val = textNode.nodeValue ?? '';
        if (val.length > 0) {
          const start = combined.length;
          combined += val;
          segments.push({ item: textNode, start, end: combined.length });
        }
        current = walker.nextNode();
      }

      if (!combined) continue;
      const matches = findTextMatches(combined, query, caseSensitive, remaining);
      for (const m of matches) {
        const mapped = mapMatchToSegments(segments, m.from, m.to);
        if (!mapped) continue;
        try {
          const range = document.createRange();
          range.setStart(mapped.startItem, mapped.startOffset);
          range.setEnd(mapped.endItem, mapped.endOffset);
          ranges.push(range);
          remaining -= 1;
        } catch {
          // Ignore transient stale range errors during live streaming updates.
        }
      }
    }

    return ranges;
  };

  const refreshThreadFind = async (scrollActive = false, resetIndex = false): Promise<void> => {
    const seq = ++findSeq;
    await tick();
    if (seq !== findSeq) return;

    if (!findOpen || !findQuery) {
      findMatchCount = 0;
      findActiveIndex = -1;
      clearThreadHighlights();
      return;
    }

    const ranges = collectThreadSearchRanges(findQuery, findCaseSensitive);
    findRanges = ranges;
    findMatchCount = ranges.length;

    if (ranges.length === 0) {
      findActiveIndex = -1;
      paintThreadHighlights([], -1);
      return;
    }

    let nextIdx = resetIndex ? 0 : findActiveIndex;
    if (nextIdx < 0 || nextIdx >= ranges.length) {
      nextIdx = 0;
    }
    findActiveIndex = nextIdx;
    paintThreadHighlights(ranges, nextIdx);
    if (scrollActive) {
      scrollRangeIntoView(ranges[nextIdx], true);
    }
  };

  const openThreadFind = (): void => {
    const sel = extractSelectionQuery(window.getSelection()?.toString() ?? '');
    if (sel) {
      findQuery = sel;
    }
    findOpen = true;
    void refreshThreadFind(true, true);
    void findBarRef?.focusAndSelect();
  };

  const stepThreadFind = (delta: 1 | -1): void => {
    if (findRanges.length === 0) return;
    const nextIdx = stepMatchIndex(findActiveIndex, findRanges.length, delta);
    findActiveIndex = nextIdx;
    paintThreadHighlights(findRanges, nextIdx);
    scrollRangeIntoView(findRanges[nextIdx], true);
  };

  const closeThreadFind = (): void => {
    findOpen = false;
    findMatchCount = 0;
    findActiveIndex = -1;
    clearThreadHighlights();
  };

  const handleGlobalFindKeydown = (e: KeyboardEvent): void => {
    // Only claim Ctrl+F when the Home thread view is actually visible (App keeps Home mounted).
    if (!scrollEl || scrollEl.offsetParent === null) return;
    if (tableModal || (e.target instanceof Element && e.target.closest('dialog[open]'))) return;
    if (e.key === 'Escape' && findOpen) {
      e.preventDefault();
      e.stopPropagation();
      closeThreadFind();
      return;
    }
    if ((e.ctrlKey || e.metaKey) && !e.altKey && !e.shiftKey && e.key.toLowerCase() === 'f') {
      if (document.querySelector('[role="dialog"]')) return;
      e.preventDefault();
      e.stopPropagation();
      openThreadFind();
    }
  };

  onMount(() => {
    window.addEventListener('keydown', handleGlobalFindKeydown, true);
  });

  onDestroy(() => {
    window.removeEventListener('keydown', handleGlobalFindKeydown, true);
    clearThreadHighlights();
    if (highlightTimer) clearTimeout(highlightTimer);
    if (jumpScrollTimer) clearTimeout(jumpScrollTimer);
    if (scrollSpyRaf) cancelAnimationFrame(scrollSpyRaf);
  });

  const copyTimers = new Map<string, ReturnType<typeof setTimeout>>();
  const codeCopyTimers = new WeakMap<HTMLElement, ReturnType<typeof setTimeout>>();

  let branchingId = $state('');
  let branchErrorId = $state('');

  const branchFrom = async (msg: ChatMessage): Promise<void> => {
    if (!onBranchMessage || branchingId || msg.streaming || !msg.persistedId) return;
    branchingId = msg.id;
    branchErrorId = '';
    try {
      await onBranchMessage(msg.persistedId);
    } catch (err) {
      console.error('Branch thread:', err);
      branchErrorId = msg.id;
    } finally {
      branchingId = '';
    }
  };

  const copyToClipboard = async (text: string): Promise<boolean> => {
    try {
      if (navigator.clipboard?.writeText) {
        await navigator.clipboard.writeText(text);
        return true;
      }
    } catch {
      // Fall through to legacy textarea copy fallback for WebView2 edge cases.
    }
    try {
      const ta = document.createElement('textarea');
      ta.value = text;
      ta.style.position = 'fixed';
      ta.style.opacity = '0';
      document.body.appendChild(ta);
      ta.select();
      const ok = document.execCommand('copy');
      document.body.removeChild(ta);
      return ok;
    } catch {
      return false;
    }
  };

  const triggerCopy = async (key: string, text: string): Promise<void> => {
    if (!text) return;
    const ok = await copyToClipboard(text);
    if (!ok) return;
    const prev = copyTimers.get(key);
    if (prev) clearTimeout(prev);
    copiedMap = { ...copiedMap, [key]: true };
    copyTimers.set(
      key,
      setTimeout(() => {
        copyTimers.delete(key);
        const next = { ...copiedMap };
        delete next[key];
        copiedMap = next;
      }, 1600),
    );
  };

  const handleMessagesClick = (e: MouseEvent): void => {
    const target = e.target;
    if (!(target instanceof Element)) return;
    const btn = target.closest<HTMLButtonElement>('.md-code-copy');
    if (!btn) return;
    e.preventDefault();
    e.stopPropagation();
    const codeEl = btn.closest('.md-code-block')?.querySelector('pre code');
    const codeText = codeEl?.textContent ?? '';
    void copyToClipboard(codeText).then((ok) => {
      if (!ok) return;
      const prev = codeCopyTimers.get(btn);
      if (prev) clearTimeout(prev);
      btn.classList.add('copied');
      btn.setAttribute('aria-label', 'Copied');
      btn.setAttribute('title', 'Copied');
      codeCopyTimers.set(
        btn,
        setTimeout(() => {
          btn.classList.remove('copied');
          btn.setAttribute('aria-label', 'Copy code');
          btn.setAttribute('title', 'Copy code');
          codeCopyTimers.delete(btn);
        }, 1600),
      );
    });
  };

  const autoResizeEdit = (): void => {
    if (!editTextareaEl) return;
    editTextareaEl.style.height = 'auto';
    editTextareaEl.style.height = `${Math.min(Math.max(editTextareaEl.scrollHeight, 21), 260)}px`;
  };

  const startEdit = (msg: ChatMessage, e?: MouseEvent): void => {
    if (streaming || !onEditUserMessage) return;
    const trigger = e?.currentTarget instanceof HTMLElement ? e.currentTarget : null;
    const bubbleEl = trigger?.closest('.msg-user-group')?.querySelector<HTMLElement>('.msg-user');
    const bubbleRect = bubbleEl?.getBoundingClientRect();
    const scrollRect = scrollEl?.getBoundingClientRect();
    editingWidthPx = bubbleRect ? Math.ceil(bubbleRect.width) : 0;
    // Open the AgentSelector menu downward when the bubble sits near the top of the scroll viewport so it never clips.
    editSelectorDropDown = Boolean(
      bubbleRect && scrollRect && bubbleRect.top - scrollRect.top < 180,
    );
    editProviderId = providerId;
    editModelId = modelId;
    editEffort = effort;
    editingMsgId = msg.id;
    editingDraft = msg.text;
    void tick().then(() => {
      autoResizeEdit();
      editTextareaEl?.focus();
      const len = editingDraft.length;
      editTextareaEl?.setSelectionRange(len, len);
    });
  };

  const cancelEdit = (): void => {
    editingMsgId = null;
    editingDraft = '';
    editingWidthPx = 0;
  };

  const submitEdit = (msgIndex: number, msg: ChatMessage): void => {
    if (streaming || !onEditUserMessage) return;
    const trimmed = editingDraft.trim();
    const hasAtts = (msg.attachments?.length ?? 0) > 0;
    if (!trimmed && !hasAtts) return;
    const selection: EditModelSelection = {
      providerId: editProviderId,
      modelId: editModelId,
      effort: editEffort,
    };
    editingMsgId = null;
    editingDraft = '';
    editingWidthPx = 0;
    void onEditUserMessage(msgIndex, trimmed, selection);
  };

  const toggleToolOpen = (key: string): void => {
    toolOpen = { ...toolOpen, [key]: !toolOpen[key] };
  };

  const toggleToolGroupOpen = (key: string): void => {
    toolGroupOpen = { ...toolGroupOpen, [key]: !toolGroupOpen[key] };
  };

  const openTabularAttachment = async (att: ChatAttachment): Promise<void> => {
    if (!projectId) return;
    tableModal = { title: att.name, loading: true, error: '', data: null };
    try {
      const res = await ReadChatAttachmentTable(projectId, att.fileName);
      const norm = normalizeBackendTableData(res);
      if (!norm) {
        tableModal = { title: att.name, loading: false, error: 'No tabular data found.', data: null };
        return;
      }
      tableModal = { title: att.name, loading: false, error: '', data: norm };
    } catch (err) {
      tableModal = {
        title: att.name,
        loading: false,
        error: err instanceof Error ? err.message : String(err),
        data: null,
      };
    }
  };

  const openProjectTableFile = async (filePath: string): Promise<void> => {
    if (!projectId || !filePath) return;
    tableModal = { title: filePath, loading: true, error: '', data: null };
    try {
      const res = await ReadProjectTable(projectId, workDir, filePath);
      const norm = normalizeBackendTableData(res);
      if (!norm) {
        tableModal = { title: filePath, loading: false, error: 'No tabular data found.', data: null };
        return;
      }
      tableModal = { title: filePath, loading: false, error: '', data: norm };
    } catch (err) {
      tableModal = {
        title: filePath,
        loading: false,
        error: err instanceof Error ? err.message : String(err),
        data: null,
      };
    }
  };

  /** Smooth height + margin + opacity + vertical glide reveal for collapsible thinking/tool panels. */
  const reveal = (node: HTMLElement, { duration = 220 }: { duration?: number } = {}) => {
    const reduced =
      typeof window !== 'undefined' &&
      window.matchMedia?.('(prefers-reduced-motion: reduce)').matches;
    if (reduced) {
      return { duration: 0, css: () => '' };
    }
    const style = getComputedStyle(node);
    const height = node.getBoundingClientRect().height;
    const marginTop = parseFloat(style.marginTop) || 0;
    const marginBottom = parseFloat(style.marginBottom) || 0;

    return {
      duration,
      easing: (t: number) => 1 - Math.pow(1 - t, 3),
      css: (t: number) => {
        const opacity = Math.min(1, t * 1.35);
        const y = (1 - t) * -4;
        return [
          'overflow: hidden',
          `height: ${t * height}px`,
          `margin-top: ${t * marginTop}px`,
          `margin-bottom: ${t * marginBottom}px`,
          `opacity: ${opacity}`,
          `transform: translateY(${y}px)`,
        ].join(';');
      },
    };
  };

  const scrollToBottomNow = (): void => {
    if (!scrollEl || scrollEl.clientHeight === 0) return;
    scrollEl.scrollTop = scrollEl.scrollHeight;
    lastScrollTop = scrollEl.scrollTop;
  };

  // Always start at the bottom whenever opening, re-opening, or switching to a chat thread.
  $effect(() => {
    const _key = sessionKey;
    const _nonce = scrollResetNonce;
    void _key;
    void _nonce;
    editingMsgId = null;
    editingDraft = '';
    editingWidthPx = 0;
    const seq = ++switchSeq;
    autoStick = true;
    jumpingToBottom = false;
    switchingThread = true;
    lastReportedActiveMsgId = null;
    void tick().then(() => {
      scrollToBottomNow();
      requestAnimationFrame(() => {
        if (seq !== switchSeq) return;
        scrollToBottomNow();
        requestAnimationFrame(() => {
          if (seq !== switchSeq) return;
          scrollToBottomNow();
          switchingThread = false;
          scheduleScrollSpy();
        });
      });
    });
  });

  // Keep pinned to the bottom across .chat-stage height transitions, tab unhides, and async image loads.
  $effect(() => {
    if (!scrollEl || !contentEl || typeof ResizeObserver === 'undefined') return;
    let rafId = 0;
    const observer = new ResizeObserver(() => {
      if (!autoStick) return;
      // Pin synchronously first so any pending scroll event sees the updated scrollTop and cannot detach autoStick.
      scrollToBottomNow();
      if (rafId !== 0) return;
      rafId = requestAnimationFrame(() => {
        rafId = 0;
        if (autoStick) {
          scrollToBottomNow();
        }
      });
    });
    observer.observe(scrollEl);
    observer.observe(contentEl);
    return () => {
      observer.disconnect();
      if (rafId !== 0) cancelAnimationFrame(rafId);
    };
  });

  // Delegate copy button clicks inside rendered markdown code blocks.
  $effect(() => {
    const el = scrollEl;
    if (!el) return;
    el.addEventListener('click', handleMessagesClick);
    const cancelEvents = ['wheel', 'pointerdown', 'touchstart', 'keydown', 'quickscrollstart'] as const;
    for (const type of cancelEvents) {
      el.addEventListener(type, cancelJumpToBottom, { passive: true });
    }
    return () => {
      el.removeEventListener('click', handleMessagesClick);
      for (const type of cancelEvents) {
        el.removeEventListener(type, cancelJumpToBottom);
      }
    };
  });

  const updateActiveUserMessage = (): void => {
    if (!onActiveUserMessageChange || !scrollEl || !contentEl) return;
    const containerRect = scrollEl.getBoundingClientRect();
    const nodes = contentEl.querySelectorAll<HTMLElement>('.msg-user-group[data-msg-id]');
    const positions: { id: string; top: number }[] = [];
    for (const node of nodes) {
      const id = node.dataset.msgId;
      if (!id) continue;
      positions.push({ id, top: node.getBoundingClientRect().top - containerRect.top });
    }
    const atBottom = scrollEl.scrollHeight - scrollEl.scrollTop - scrollEl.clientHeight <= 24;
    const nextActive = findActiveOutlineId(positions, 72, atBottom);
    if (nextActive !== lastReportedActiveMsgId) {
      lastReportedActiveMsgId = nextActive;
      onActiveUserMessageChange(nextActive);
    }
  };

  const scheduleScrollSpy = (): void => {
    if (!onActiveUserMessageChange || scrollSpyRaf !== 0) return;
    scrollSpyRaf = requestAnimationFrame(() => {
      scrollSpyRaf = 0;
      updateActiveUserMessage();
    });
  };

  export const scrollToMessage = (messageId: string): void => {
    if (!scrollEl || !contentEl || !messageId) return;
    const nodes = contentEl.querySelectorAll<HTMLElement>('[data-msg-id]');
    let target: HTMLElement | null = null;
    for (const node of nodes) {
      if (node.dataset.msgId === messageId || node.dataset.persistedId === messageId) {
        target = node;
        break;
      }
    }
    if (!target) return;
    const containerRect = scrollEl.getBoundingClientRect();
    const targetRect = target.getBoundingClientRect();
    const targetTop = Math.max(0, scrollEl.scrollTop + (targetRect.top - containerRect.top) - 18);
    beginProgrammaticTargetScroll();
    scrollEl.scrollTo({ top: targetTop, behavior: 'smooth' });
    const resolvedId = target.dataset.msgId ?? messageId;
    if (target.classList.contains('msg-user-group')) {
      lastReportedActiveMsgId = resolvedId;
      onActiveUserMessageChange?.(resolvedId);
    }
    if (highlightTimer) clearTimeout(highlightTimer);
    highlightedMsgId = resolvedId;
    highlightTimer = setTimeout(() => {
      highlightedMsgId = null;
    }, 900);
  };

  const handleScroll = (): void => {
    if (!scrollEl || scrollEl.clientHeight === 0) return;
    if (switchingThread) {
      scrollToBottomNow();
      return;
    }
    if (jumpingToMessage) {
      // Ignore intermediate smooth-scroll frames so autoStick near bottom never snaps back and cancels the jump.
      lastScrollTop = scrollEl.scrollTop;
      return;
    }
    const next = resolveAutoStickOnScroll(
      { autoStick, jumpingToBottom, prevScrollTop: lastScrollTop },
      {
        scrollTop: scrollEl.scrollTop,
        scrollHeight: scrollEl.scrollHeight,
        clientHeight: scrollEl.clientHeight,
      },
    );
    autoStick = next.autoStick;
    jumpingToBottom = next.jumpingToBottom;
    lastScrollTop = next.nextScrollTop;
    if (next.shouldSnapToBottom) {
      scrollToBottomNow();
    }
    scheduleScrollSpy();
  };

  // Any direct user scroll input cancels an in-flight programmatic scroll animation.
  const cancelJumpToBottom = (): void => {
    jumpingToBottom = false;
    if (jumpingToMessage) {
      endProgrammaticTargetScroll();
    }
  };

  const jumpToBottom = (): void => {
    if (!scrollEl) return;
    autoStick = true;
    jumpingToBottom = true;
    scrollEl.scrollTo({ top: scrollEl.scrollHeight, behavior: 'smooth' });
  };

  // Keep viewport pinned to the live stream whenever new tokens, tool rows, checklists, questions, or approvals arrive.
  $effect(() => {
    const last = messages[messages.length - 1];
    const lastPart = last?.parts?.[last.parts.length - 1];
    const checklistSig = last?.parts
      ?.find((p) => p.kind === 'checklist')
      ?.checklist?.items.map((i) => `${i.status}:${i.text}`)
      .join('|') ?? '';
    const questionSig = last?.parts
      ?.filter((p) => p.kind === 'question')
      .map((p) => `${p.question?.questionId}:${p.question?.status}`)
      .join('|') ?? '';
    const _track = `${sessionKey}:${messages.length}:${approvals.length}:${last?.id ?? ''}:${last?.text.length ?? 0}:${last?.parts?.length ?? 0}:${lastPart?.text?.length ?? 0}:${lastPart?.tool?.output?.length ?? 0}:${checklistSig}:${questionSig}:${last?.streaming ?? false}`;
    void _track;
    if (autoStick && scrollEl) {
      void tick().then(() => {
        scrollToBottomNow();
        scheduleScrollSpy();
      });
    }
    if (findOpen && findQuery) {
      void refreshThreadFind(false, false);
    }
  });

  // Re-index thread highlights when thinking/tool/checklist panels expand or collapse while Find is open.
  $effect(() => {
    const checklistTrack = Object.entries(checklistOpen)
      .map(([k, v]) => `${k}:${v}`)
      .join(',');
    const _expandTrack = `${Object.keys(thinkingOpen).filter((k) => thinkingOpen[k]).length}:${Object.keys(toolOpen).filter((k) => toolOpen[k]).length}:${Object.keys(toolGroupOpen).filter((k) => toolGroupOpen[k]).length}:${checklistTrack}`;
    void _expandTrack;
    if (findOpen && findQuery) {
      void refreshThreadFind(false, false);
    }
  });
</script>

<svelte:window
  onkeydown={(e) => {
    if (e.key === 'Escape') {
      if (tableModal) {
        tableModal = null;
      } else if (editingMsgId) {
        if (contentEl?.querySelector('.msg-user.editing .agent-bar.menu-open')) return;
        cancelEdit();
      }
    }
  }}
/>

{#snippet copyIcon(copied: boolean)}
  {#if copied}
    <svg viewBox="0 0 16 16" fill="none" aria-hidden="true">
      <path class="groove" d="M3.5 8.5L6.5 11.5L12.5 4.75" />
      <path class="leds leds-check" d="M3.5 8.5L6.5 11.5L12.5 4.75" />
    </svg>
  {:else}
    <svg viewBox="0 0 16 16" fill="none" aria-hidden="true">
      <rect class="groove" x="5.5" y="5.5" width="8" height="8" rx="1.5" />
      <path
        class="groove"
        d="M10.5 5.5V3.5C10.5 2.95 10.05 2.5 9.5 2.5H3.5C2.95 2.5 2.5 2.95 2.5 3.5V9.5C2.5 10.05 2.95 10.5 3.5 10.5H5.5"
      />
      <rect class="leds leds-copy-front" x="5.5" y="5.5" width="8" height="8" rx="1.5" />
      <path
        class="leds leds-copy-back"
        d="M10.5 5.5V3.5C10.5 2.95 10.05 2.5 9.5 2.5H3.5C2.95 2.5 2.5 2.95 2.5 3.5V9.5C2.5 10.05 2.95 10.5 3.5 10.5H5.5"
      />
    </svg>
  {/if}
{/snippet}

{#snippet branchAction(msg: ChatMessage)}
  {#if onBranchMessage && msg.persistedId}
    <button
      type="button"
      class="msg-action-btn"
      class:busy={branchingId === msg.id}
      aria-label="Branch into a new thread from this message"
      aria-busy={branchingId === msg.id || undefined}
      title="Branch into a new thread"
      disabled={Boolean(branchingId)}
      onclick={() => void branchFrom(msg)}
    >
      <svg viewBox="0 0 16 16" fill="none" aria-hidden="true">
        <circle class="groove" cx="4.5" cy="3.5" r="1.5" />
        <circle class="groove" cx="4.5" cy="12.5" r="1.5" />
        <circle class="groove" cx="11.5" cy="5" r="1.5" />
        <path class="groove" d="M4.5 5v6" />
        <path class="groove" d="M11.5 6.5c0 2.5-7 2-7 4.5" />
        <circle class="leds leds-branch-node" cx="4.5" cy="3.5" r="1.5" />
        <circle class="leds leds-branch-node" cx="4.5" cy="12.5" r="1.5" />
        <circle class="leds leds-branch-node" cx="11.5" cy="5" r="1.5" />
        <path class="leds leds-branch-trunk" d="M4.5 5v6" />
        <path class="leds leds-branch-curve" d="M11.5 6.5c0 2.5-7 2-7 4.5" />
      </svg>
    </button>
    {#if branchErrorId === msg.id}
      <span class="branch-error" role="alert">Couldn’t branch here. Try reopening the thread.</span>
    {/if}
  {/if}
{/snippet}

<section class="chat-feed" aria-label="Agent conversation">
  <FindBar
    bind:this={findBarRef}
    open={findOpen}
    query={findQuery}
    caseSensitive={findCaseSensitive}
    matchCount={findMatchCount}
    activeIndex={findActiveIndex}
    placeholder="Find in thread…"
    ariaLabel="Find in conversation thread"
    onQueryChange={(next) => {
      findQuery = next;
      void refreshThreadFind(true, true);
    }}
    onToggleCaseSensitive={() => {
      findCaseSensitive = !findCaseSensitive;
      void refreshThreadFind(true, true);
    }}
    onPrev={() => stepThreadFind(-1)}
    onNext={() => stepThreadFind(1)}
    onClose={closeThreadFind}
  />
  <div class="messages" bind:this={scrollEl} onscroll={handleScroll}>
    <div class="messages-inner" bind:this={contentEl}>
    {#each messages as msg, msgIndex (msg.id)}
      {#if msg.role === 'user'}
        {@const segments = splitUserTicketMentions(msg.text, tickets)}
        {@const atts = msg.attachments ?? []}
        {@const isEditing = editingMsgId === msg.id}
        {@const userCopyKey = `u:${msg.id}`}
        <div
          class="msg-user-group"
          class:editing={isEditing}
          data-msg-id={msg.id}
          data-persisted-id={msg.persistedId ?? msg.id}
          style={isEditing && editingWidthPx > 0 ? `width: ${editingWidthPx}px` : undefined}
        >
          <article class="msg-user" class:editing={isEditing} class:jump-highlight={highlightedMsgId === msg.id}>
            {#if atts.length > 0}
              <div class="user-attachments">
                {#each atts as att (att.id)}
                  {#if isTabularAttachment(att.name, att.mimeType)}
                    {@const tabFmt = detectTabularFormatFromPath(att.name) ?? 'csv'}
                    <button
                      type="button"
                      class="user-att-table"
                      title={`View ${att.name} as table`}
                      onclick={() => void openTabularAttachment(att)}
                    >
                      <span class="att-fmt fmt-{tabFmt}">{tabFmt.toUpperCase()}</span>
                      <span class="att-file-name">{att.name}</span>
                    </button>
                  {:else}
                    <button
                      type="button"
                      class="user-att-thumb"
                      title={att.name}
                      aria-label={`Preview ${att.name}`}
                      aria-haspopup="dialog"
                      onclick={() => onPreviewImage(att)}
                    >
                      <img src={att.url} alt={att.name} />
                    </button>
                  {/if}
                {/each}
              </div>
            {/if}
            {#if isEditing}
              <textarea
                bind:this={editTextareaEl}
                bind:value={editingDraft}
                class="user-edit-input"
                rows="1"
                aria-label="Edit prompt"
                oninput={autoResizeEdit}
                onkeydown={(e) => {
                  if (e.key === 'Escape') {
                    if (contentEl?.querySelector('.msg-user.editing .agent-bar.menu-open')) return;
                    e.preventDefault();
                    cancelEdit();
                  } else if (e.key === 'Enter' && (!e.shiftKey || e.ctrlKey || e.metaKey)) {
                    e.preventDefault();
                    submitEdit(msgIndex, msg);
                  }
                }}
              ></textarea>
              <div class="user-edit-footer">
                <div class="user-edit-selector">
                  {#if providers.length > 0}
                    <AgentSelector
                      inline
                      dropDown={editSelectorDropDown}
                      {providers}
                      providerId={editProviderId}
                      modelId={editModelId}
                      effort={editEffort}
                      {modelConfig}
                      disabled={streaming}
                      onChange={(next) => {
                        editProviderId = next.providerId;
                        editModelId = next.modelId;
                        editEffort = next.effort;
                      }}
                    />
                  {/if}
                </div>
                <div class="user-edit-actions">
                  <button
                    type="button"
                    class="edit-icon-btn cancel"
                    aria-label="Cancel edit"
                    title="Cancel (Esc)"
                    onmousedown={(e) => e.preventDefault()}
                    onclick={cancelEdit}
                  >
                    <svg viewBox="0 0 14 14" fill="none" aria-hidden="true">
                      <line class="groove" x1="3.5" y1="3.5" x2="10.5" y2="10.5" />
                      <line class="groove" x1="10.5" y1="3.5" x2="3.5" y2="10.5" />
                      <line class="leds leds-x" x1="3.5" y1="3.5" x2="10.5" y2="10.5" />
                      <line class="leds leds-x" x1="10.5" y1="3.5" x2="3.5" y2="10.5" />
                    </svg>
                  </button>
                  <button
                    type="button"
                    class="edit-icon-btn save"
                    aria-label="Save and send"
                    title="Save & send (Enter)"
                    disabled={streaming || (!editingDraft.trim() && atts.length === 0)}
                    onmousedown={(e) => e.preventDefault()}
                    onclick={() => submitEdit(msgIndex, msg)}
                  >
                    <svg viewBox="0 0 14 14" fill="none" aria-hidden="true">
                      <line class="groove" x1="2" y1="7" x2="11.5" y2="7" />
                      <path class="groove" d="M7.5 3L11.5 7L7.5 11" />
                      <line class="leds leds-shaft" x1="2" y1="7" x2="11.5" y2="7" />
                      <path class="leds leds-head" d="M7.5 3L11.5 7L7.5 11" />
                    </svg>
                  </button>
                </div>
              </div>
            {:else if msg.text.trim().length > 0}
              <p class="user-text">
                {#each segments as seg}
                  {#if seg.kind === 'ticket'}
                    {@const sm = statusMeta(seg.ticket.status)}
                    <button
                      type="button"
                      class="user-ticket-chip"
                      style="--st-color: {sm.color}; --st-glow: {sm.glow}"
                      title={`${seg.ticket.title} - ${sm.label} (click to edit)`}
                      onclick={() => onInspectTicket?.(seg.ticket)}
                    >
                      <span class="user-chip-dot" aria-hidden="true"></span>
                      <span class="user-chip-label">{seg.ticket.title}</span>
                    </button>
                  {:else if seg.kind === 'tool'}
                    <span
                      class="user-tool-chip"
                      title={`${seg.tool.token} - ${seg.tool.description}`}
                    >
                      <span class="user-chip-label">{seg.tool.token}</span>
                    </span>
                  {:else}
                    {seg.text}
                  {/if}
                {/each}
              </p>
            {/if}
          </article>

          {#if !isEditing}
            <div class="msg-actions user-actions" class:copied={Boolean(copiedMap[userCopyKey])}>
              {#if msg.text.trim().length > 0}
                <button
                  type="button"
                  class="msg-action-btn"
                  class:copied={Boolean(copiedMap[userCopyKey])}
                  aria-label={copiedMap[userCopyKey] ? 'Copied prompt' : 'Copy prompt'}
                  title={copiedMap[userCopyKey] ? 'Copied' : 'Copy prompt'}
                  onclick={() => void triggerCopy(userCopyKey, msg.text)}
                >
                  {@render copyIcon(Boolean(copiedMap[userCopyKey]))}
                </button>
              {/if}

              {#if onEditUserMessage}
                <button
                  type="button"
                  class="msg-action-btn"
                  disabled={streaming}
                  aria-label="Edit prompt"
                  title={streaming ? 'Wait for response or press Ctrl+C to edit' : 'Edit prompt & resend'}
                  onclick={(e) => startEdit(msg, e)}
                >
                  <svg viewBox="0 0 16 16" fill="none" aria-hidden="true">
                    <path
                      class="groove"
                      d="M11.35 2.65a1.5 1.5 0 0 1 2.12 2.12L6.2 12.04 3 13l.96-3.2 7.39-7.15Z"
                    />
                    <path
                      class="leds leds-edit"
                      d="M11.35 2.65a1.5 1.5 0 0 1 2.12 2.12L6.2 12.04 3 13l.96-3.2 7.39-7.15Z"
                    />
                  </svg>
                </button>
              {/if}
              {@render branchAction(msg)}
            </div>
          {/if}
        </div>
      {:else}
        {@const pMeta = providerMeta(msg.providerId ?? 'gemini', 'Gemini')}
        {@const eMeta = effortMeta(msg.effort ?? 'high')}
        {@const visibleParts = getVisibleParts(msg)}
        {@const { bodyParts, checklistParts } = partitionChecklistParts(visibleParts)}
        {@const displayItems = groupDisplayParts(bodyParts, Boolean(msg.streaming))}
        {@const previews = msg.attachments ?? []}
        {@const waitingForImage = msg.streaming && msg.generatingImage}
        <article
          class="msg-assistant"
          class:streaming={Boolean(msg.streaming)}
          class:jump-highlight={highlightedMsgId === msg.id}
          data-msg-id={msg.id}
          data-persisted-id={msg.persistedId ?? msg.id}
        >
          <div class="assistant-meta">
            <span class="meta-provider" style="color: {pMeta.color}">{pMeta.label.toUpperCase()}</span>
            <span class="meta-sep" aria-hidden="true">//</span>
            <span class="meta-model">{(msg.modelName ?? 'Neon').toUpperCase()}</span>
            {#if msg.effort !== ''}
              <span class="meta-sep" aria-hidden="true">·</span>
              <span class="meta-effort" style="color: {eMeta.color}">{eMeta.label.toUpperCase()}</span>
            {/if}
            {#if !msg.streaming && msg.error === 'Stopped'}
              <span class="meta-stopped">STOPPED</span>
            {:else if !msg.streaming && msg.durationSeconds && msg.durationSeconds > 0}
              <span class="meta-time">{msg.durationSeconds.toFixed(1)}s</span>
            {/if}
          </div>

          {#snippet toolCard(toolPart: ChatMessagePart)}
            {#if toolPart.tool}
              {@const toolKey = `${msg.id}:${toolPart.id}`}
              {@const isToolOpen = Boolean(toolOpen[toolKey])}
              {@const hasOutput = Boolean(toolPart.tool.output)}
              {@const xlsxToolPath = projectId ? extractXlsxPathFromSummary(toolPart.tool.summary ?? '') : null}
              <div class="tool-card" class:open={isToolOpen}>
                <div class="tool-summary-row">
                  <button
                    type="button"
                    class="tool-summary"
                    class:expandable={hasOutput}
                    aria-expanded={hasOutput ? isToolOpen : undefined}
                    onclick={() => {
                      if (hasOutput) toggleToolOpen(toolKey);
                    }}
                  >
                    <span
                      class="tool-dot"
                      class:running={toolPart.tool.status === 'running'}
                      aria-hidden="true"
                    ></span>
                    <span class="tool-name">{formatDisplayToolName(toolPart.tool.name)}</span>
                    {#if toolPart.tool.summary}
                      <span class="tool-arg">{toolPart.tool.summary}</span>
                    {/if}
                    {#if toolPart.tool.status === 'done' && toolPart.tool.durationSeconds !== undefined}
                      <span class="tool-dur">{toolPart.tool.durationSeconds.toFixed(1)}s</span>
                    {/if}
                  </button>
                  {#if xlsxToolPath}
                    <IconButton
                      compact
                      icon="table"
                      label={`Preview ${xlsxToolPath} as table`}
                      style="margin-right: 8px; color: #86efac"
                      onclick={() => void openProjectTableFile(xlsxToolPath)}
                    />
                  {/if}
                </div>
                {#if isToolOpen && toolPart.tool.output}
                  {@const parsedToolTable = parseToolTabularOutput(toolPart.tool.summary ?? '', toolPart.tool.output)}
                  <div class="tool-output-wrap" transition:reveal={{ duration: 200 }}>
                    {#if parsedToolTable}
                      <DataTableViewer
                        format={parsedToolTable.format}
                        label={parsedToolTable.label}
                        sheets={[parsedToolTable.sheet]}
                        raw={parsedToolTable.raw}
                        maxHeight="300px"
                      />
                    {:else}
                      <pre class="tool-output">{toolPart.tool.output}</pre>
                    {/if}
                  </div>
                {/if}
              </div>
            {/if}
          {/snippet}

          {#snippet thinkingRow(thinkPart: ChatMessagePart, thinkIdx: number, nested: boolean)}
            {@const thinkKey = thinkingPartKey(msg.id, thinkPart.id)}
            {@const thinkActive = !nested && isThinkingPartActive(Boolean(msg.streaming), bodyParts, thinkIdx)}
            {@const thinkOpen = isThinkingOpen(thinkingOpen, msg.id, thinkPart.id, thinkActive)}
            <div class="tool-group thinking-group" class:nested-thinking={nested} class:expanded={thinkOpen}>
              <button
                type="button"
                class="tool-group-trigger"
                class:running={thinkActive}
                class:expanded={thinkOpen}
                aria-expanded={thinkOpen}
                onclick={() => {
                  thinkingOpen = toggleThinkingOpen(thinkingOpen, thinkKey, thinkOpen);
                }}
              >
                <span class="tool-group-dot" class:running={thinkActive} aria-hidden="true"></span>
                <span class="tool-group-text">
                  <span class="tool-group-label">Thinking</span>
                </span>
                <svg
                  class="tool-group-chevron"
                  class:open={thinkOpen}
                  viewBox="0 0 12 12"
                  fill="none"
                  aria-hidden="true"
                >
                  <path
                    d="M4.25 2.75L7.75 6L4.25 9.25"
                    stroke="currentColor"
                    stroke-width="1.35"
                    stroke-linecap="round"
                    stroke-linejoin="round"
                  />
                </svg>
              </button>
              {#if thinkOpen}
                <div class="thinking-content" transition:reveal={{ duration: 220 }}>
                  <pre class="thinking-body">{thinkPart.text ?? ''}</pre>
                </div>
              {/if}
            </div>
          {/snippet}

          {#snippet categoryGroup(group: CategoryToolGroup)}
            {@const groupKey = `${msg.id}:${group.id}`}
            {@const isGroupOpen = Boolean(toolGroupOpen[groupKey])}
            <div class="tool-group" class:expanded={isGroupOpen}>
              <button
                type="button"
                class="tool-group-trigger"
                class:running={group.running}
                class:expanded={isGroupOpen}
                aria-expanded={isGroupOpen}
                onclick={() => toggleToolGroupOpen(groupKey)}
              >
                <span class="tool-group-dot" class:running={group.running} aria-hidden="true"></span>
                <span class="tool-group-text">
                  {#if group.showCount}
                    {#key group.count}<span class="tool-group-count">{group.count}</span>{/key}
                  {/if}
                  <span class="tool-group-label">{group.label}</span>
                </span>
                <svg
                  class="tool-group-chevron"
                  class:open={isGroupOpen}
                  viewBox="0 0 12 12"
                  fill="none"
                  aria-hidden="true"
                >
                  <path
                    d="M4.25 2.75L7.75 6L4.25 9.25"
                    stroke="currentColor"
                    stroke-width="1.35"
                    stroke-linecap="round"
                    stroke-linejoin="round"
                  />
                </svg>
              </button>
              {#if isGroupOpen}
                <div class="tool-group-items" transition:reveal={{ duration: 220 }}>
                  {#each group.parts as groupedPart (groupedPart.id)}
                    {@render toolCard(groupedPart)}
                  {/each}
                </div>
              {/if}
            </div>
          {/snippet}

          {#each displayItems as item (item.kind === 'part' ? item.part.id : item.id)}
            {#if item.kind === 'activity_section'}
              {@const sectionKey = `${msg.id}:${item.id}`}
              {@const isSectionOpen = Boolean(toolGroupOpen[sectionKey])}
              <div class="tool-group section-group" class:expanded={isSectionOpen}>
                <button
                  type="button"
                  class="tool-group-trigger"
                  class:running={item.running}
                  class:expanded={isSectionOpen}
                  aria-expanded={isSectionOpen}
                  onclick={() => toggleToolGroupOpen(sectionKey)}
                >
                  <span class="tool-group-dot" class:running={item.running} aria-hidden="true"></span>
                  <span class="tool-group-text">
                    {#key item.count}<span class="tool-group-count">{item.count}</span>{/key}
                    <span class="tool-group-label">{item.label}</span>
                  </span>
                  <svg
                    class="tool-group-chevron"
                    class:open={isSectionOpen}
                    viewBox="0 0 12 12"
                    fill="none"
                    aria-hidden="true"
                  >
                    <path
                      d="M4.25 2.75L7.75 6L4.25 9.25"
                      stroke="currentColor"
                      stroke-width="1.35"
                      stroke-linecap="round"
                      stroke-linejoin="round"
                    />
                  </svg>
                </button>
                {#if isSectionOpen}
                  <div class="tool-group-items section-items" transition:reveal={{ duration: 220 }}>
                    {#each item.items as child (child.kind === 'thinking' ? child.part.id : child.id)}
                      {#if child.kind === 'thinking'}
                        {@render thinkingRow(child.part, child.partIndex, true)}
                      {:else}
                        {@render categoryGroup(child)}
                      {/if}
                    {/each}
                  </div>
                {/if}
              </div>
            {:else if item.kind === 'tool_group'}
              {@render categoryGroup(item)}
            {:else}
              {@const part = item.part}
              {@const idx = item.partIndex}
              {#if part.kind === 'thinking'}
                {@render thinkingRow(part, idx, false)}
              {:else if part.kind === 'tool' && part.tool}
                {@render toolCard(part)}
              {:else if part.kind === 'question' && part.question}
                <QuestionCard block={part.question} onAnswer={onAnswerQuestion} />
              {:else if part.kind === 'text'}
                {@const mdSegments = splitMarkdownSegments(part.text ?? '')}
                {@const isLastStreamingPart = Boolean(msg.streaming) && idx === bodyParts.length - 1}
                {#each mdSegments as seg, segIdx (`${part.id}:${segIdx}:${seg.kind}`)}
                  {#if seg.kind === 'table'}
                    <DataTableViewer
                      format={seg.format}
                      label={seg.label}
                      sheets={[seg.sheet]}
                      raw={seg.raw}
                    />
                  {:else}
                    {@const isLiveSegment = isLastStreamingPart && segIdx === mdSegments.length - 1}
                    <div class="assistant-body md">
                      {@html renderMarkdown(seg.text, isLiveSegment)}
                      {#if isLiveSegment}
                        <span class="stream-cursor" aria-hidden="true"></span>
                      {/if}
                    </div>
                  {/if}
                {/each}
                {#if isLastStreamingPart && mdSegments.length > 0 && mdSegments[mdSegments.length - 1].kind === 'table'}
                  <span class="stream-cursor" aria-hidden="true"></span>
                {/if}
              {/if}
            {/if}
          {/each}

          {#each checklistParts as part (part.id)}
            {#if part.checklist}
              {@const progress = checklistProgress(part.checklist.items)}
              {@const clKey = checklistPartKey(msg.id, part.id)}
              {@const clDefaultOpen = Boolean(msg.streaming)}
              {@const clOpen = isChecklistOpen(checklistOpen, msg.id, part.id, clDefaultOpen)}
              {@const activeStep = getActiveChecklistItem(part.checklist.items)}
              {@const allDone = progress.total > 0 && progress.done === progress.total}
              <section
                class="checklist-card"
                class:expanded={clOpen}
                class:streaming={Boolean(msg.streaming)}
                class:complete={allDone}
                aria-label={part.checklist.title || 'Agent checklist'}
              >
                <button
                  type="button"
                  class="checklist-head"
                  aria-expanded={clOpen}
                  onclick={() => {
                    checklistOpen = toggleChecklistOpen(checklistOpen, clKey, clOpen, clDefaultOpen);
                  }}
                >
                  <span class="checklist-head-left">
                    {#if !clOpen && allDone}
                      <svg class="checklist-done-check" viewBox="0 0 12 12" fill="none" aria-hidden="true">
                        <path
                          d="M2.5 6.2L5 8.7L9.5 3.6"
                          stroke="currentColor"
                          stroke-width="1.6"
                          stroke-linecap="round"
                          stroke-linejoin="round"
                        />
                      </svg>
                    {:else if !clOpen && msg.streaming && activeStep}
                      <span class="checklist-pulse-dot" aria-hidden="true"></span>
                    {/if}
                    <span class="checklist-title">
                      {(part.checklist.title || 'WORKING ON').toUpperCase()}
                    </span>
                    {#if !clOpen && msg.streaming && activeStep}
                      <span class="checklist-summary">
                        {activeStep.activeForm || activeStep.text}
                      </span>
                    {/if}
                  </span>
                  <span class="checklist-head-right">
                    <span class="checklist-count" class:complete={allDone}>
                      {progress.done}/{progress.total}
                    </span>
                    <svg
                      class="checklist-chevron"
                      class:open={clOpen}
                      viewBox="0 0 12 12"
                      fill="none"
                      aria-hidden="true"
                    >
                      <path
                        d="M4.25 2.75L7.75 6L4.25 9.25"
                        stroke="currentColor"
                        stroke-width="1.35"
                        stroke-linecap="round"
                        stroke-linejoin="round"
                      />
                    </svg>
                  </span>
                </button>
                <div class="checklist-track" aria-hidden="true">
                  <div class="checklist-fill" style="width: {progress.pct}%"></div>
                </div>
                {#if clOpen}
                  <div class="checklist-body" transition:reveal={{ duration: 200 }}>
                    <ul class="checklist-items">
                      {#each part.checklist.items as cItem, itemIdx (cItem.id || `${itemIdx}-${cItem.text}`)}
                        <li
                          class="checklist-item"
                          class:completed={cItem.status === 'completed'}
                          class:in-progress={cItem.status === 'in_progress'}
                          class:cancelled={cItem.status === 'cancelled'}
                        >
                          <span class="checklist-icon" aria-hidden="true">
                            {#if cItem.status === 'completed'}
                              <svg viewBox="0 0 12 12" fill="none">
                                <path
                                  d="M2.5 6.2L5 8.7L9.5 3.6"
                                  stroke="currentColor"
                                  stroke-width="1.6"
                                  stroke-linecap="round"
                                  stroke-linejoin="round"
                                />
                              </svg>
                            {:else if cItem.status === 'in_progress'}
                              <span class="checklist-pulse-dot"></span>
                            {:else if cItem.status === 'cancelled'}
                              <span class="checklist-cancel-x">×</span>
                            {:else}
                              <span class="checklist-pending-ring"></span>
                            {/if}
                          </span>
                          <span class="checklist-text">
                            {msg.streaming && cItem.status === 'in_progress' && cItem.activeForm
                              ? cItem.activeForm
                              : cItem.text}
                          </span>
                        </li>
                      {/each}
                    </ul>
                  </div>
                {/if}
              </section>
            {/if}
          {/each}

          <!-- Keep the same plate mounted as each pending slot receives its image. -->
          {#each waitingForImage ? [...previews, undefined] : previews as preview, slot (slot)}
            {#if preview?.mimeType?.startsWith('model/')}
              {#key preview.id}
                <ModelViewer model={preview} />
              {/key}
            {:else}
              <GeneratedImage image={preview} {onPreviewImage} />
            {/if}
          {/each}
          {#if msg.streaming && !waitingForImage}
            <div class="stream-dots" role="status" aria-label="Agent running">
              <span aria-hidden="true"></span>
              <span aria-hidden="true"></span>
              <span aria-hidden="true"></span>
              <span aria-hidden="true"></span>
              <span aria-hidden="true"></span>
            </div>
          {/if}

          {#if msg.error === 'Stopped'}
            {#if visibleParts.length === 0 && !msg.attachments?.length}
              <p class="assistant-stopped">Stopped before responding.</p>
            {/if}
          {:else if msg.error}
            <p class="assistant-error" role="alert">{msg.error}</p>
          {/if}

          {#if !msg.streaming}
            {@const assistantCopyText = extractAssistantCopyText(msg)}
            {@const assistantCopyKey = `a:${msg.id}`}
            <div class="msg-actions assistant-actions" class:copied={Boolean(copiedMap[assistantCopyKey])}>
              {#if assistantCopyText.length > 0}
                <button
                  type="button"
                  class="msg-action-btn"
                  class:copied={Boolean(copiedMap[assistantCopyKey])}
                  aria-label={copiedMap[assistantCopyKey] ? 'Copied response' : 'Copy response'}
                  title={copiedMap[assistantCopyKey] ? 'Copied' : 'Copy response'}
                  onclick={() => void triggerCopy(assistantCopyKey, assistantCopyText)}
                >
                  {@render copyIcon(Boolean(copiedMap[assistantCopyKey]))}
                </button>
              {/if}
              {@render branchAction(msg)}
            </div>
          {/if}
        </article>
      {/if}
    {/each}

    {#if approvals.length > 0}
      <div class="approvals-list">
        {#each approvals as req (req.approvalId)}
          <div class="approval-card">
            <div class="approval-copy">
              <span class="approval-label">{approvalHeading(req)}</span>
              <span class="approval-title" title={approvalTitle(req)}>{approvalTitle(req)}</span>
            </div>
            <div class="approval-actions">
              <button
                type="button"
                class="approval-btn accept"
                onclick={() => onResolveApproval?.(req.approvalId, true)}
              >
                ACCEPT
              </button>
              <button
                type="button"
                class="approval-btn deny"
                onclick={() => onResolveApproval?.(req.approvalId, false)}
              >
                DENY
              </button>
            </div>
          </div>
        {/each}
      </div>
    {/if}
    </div>
  </div>

  <button
    type="button"
    class="jump-bottom"
    class:visible={!autoStick}
    tabindex={autoStick ? -1 : 0}
    aria-hidden={autoStick}
    aria-label="Scroll to bottom"
    title="Scroll to bottom"
    onclick={jumpToBottom}
  >
    <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
      <path d="M12 5v14" />
      <path d="M6 13l6 6 6-6" />
    </svg>
  </button>

  {#if tableModal}
    <div
      class="table-modal-backdrop"
      role="presentation"
      onpointerdown={(e) => {
        tableModalBackdropDown = e.target === e.currentTarget;
      }}
      onclick={(e) => {
        if (tableModalBackdropDown && e.target === e.currentTarget) {
          tableModal = null;
        }
        tableModalBackdropDown = false;
      }}
    >
      <div class="table-modal-dialog" role="dialog" aria-modal="true" aria-label={tableModal.title}>
        <div class="table-modal-head">
          <span class="table-modal-title" title={tableModal.title}>{tableModal.title}</span>
          <button
            type="button"
            class="table-modal-close"
            aria-label="Close table preview"
            onclick={() => (tableModal = null)}
          >
            ×
          </button>
        </div>
        <div class="table-modal-body">
          {#if tableModal.loading}
            <div class="table-modal-status">Loading spreadsheet…</div>
          {:else if tableModal.error}
            <div class="table-modal-status error">{tableModal.error}</div>
          {:else if tableModal.data}
            <DataTableViewer
              format={tableModal.data.format}
              label={tableModal.title}
              sheets={tableModal.data.sheets}
              raw={tableModal.data.raw}
              embedded={true}
              maxHeight="calc(82vh - 110px)"
            />
          {/if}
        </div>
      </div>
    </div>
  {/if}
</section>

<style>
  .chat-feed {
    position: relative;
    width: 100%;
    height: 100%;
    min-height: 0;
    display: flex;
    flex-direction: column;
  }

  :global(::highlight(chat-find)) {
    background-color: rgba(245, 158, 11, 0.28);
    color: inherit;
  }

  :global(::highlight(chat-find-active)) {
    background-color: rgba(245, 158, 11, 0.68);
    color: #09090b;
  }

  .messages {
    flex: 1 1 0;
    min-height: 0;
    overflow-y: auto;
    overflow-anchor: none;
    padding: 18px 4px 16px 0;
  }

  .jump-bottom {
    position: absolute;
    left: 50%;
    bottom: 6px;
    z-index: 5;
    display: grid;
    place-items: center;
    padding: 4px;
    border: none;
    background: none;
    color: #a1a1aa;
    cursor: pointer;
    opacity: 0;
    pointer-events: none;
    transform: translate(-50%, 6px);
    transition:
      opacity 160ms ease,
      transform 160ms ease,
      color 140ms ease;
  }

  .jump-bottom.visible {
    opacity: 1;
    pointer-events: auto;
    transform: translate(-50%, 0);
  }

  .jump-bottom:hover,
  .jump-bottom:focus-visible {
    color: #f4f4f5;
  }

  .jump-bottom:focus-visible {
    outline: none;
    filter: drop-shadow(0 0 4px rgba(244, 244, 245, 0.45));
  }

  .messages-inner {
    display: flex;
    flex-direction: column;
    gap: 20px;
  }

  .messages::-webkit-scrollbar {
    width: 6px;
  }

  .messages::-webkit-scrollbar-track {
    background: transparent;
  }

  .messages::-webkit-scrollbar-thumb {
    background: #27272a;
    border-radius: 3px;
  }

  .messages::-webkit-scrollbar-thumb:hover {
    background: #3f3f46;
  }

  .msg-user-group {
    align-self: flex-end;
    max-width: 82%;
    display: flex;
    flex-direction: column;
    align-items: flex-end;
    gap: 5px;
  }

  .msg-user-group.editing {
    min-width: min(260px, 82%);
    max-width: 82%;
  }

  /* Carved user message pocket matching .etched-well. */
  .msg-user {
    max-width: 100%;
    padding: 10px 14px;
    border-radius: 10px;
    background: #141417;
    border: 1px solid #09090b;
    box-shadow:
      inset 0 2px 5px rgba(0, 0, 0, 0.5),
      0 1px 0 rgba(255, 255, 255, 0.07);
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .msg-user.editing {
    width: 100%;
  }

  .msg-user.jump-highlight {
    box-shadow:
      inset 0 2px 5px rgba(0, 0, 0, 0.5),
      0 0 0 1px rgba(228, 228, 231, 0.24),
      0 0 16px rgba(228, 228, 231, 0.1);
    transition: box-shadow 260ms ease;
  }

  .user-edit-input {
    width: 100%;
    min-height: 21px;
    max-height: 260px;
    padding: 0;
    border: none;
    outline: none;
    resize: none;
    background: transparent;
    font: inherit;
    font-size: 13.5px;
    line-height: 1.55;
    color: #e4e4e7;
  }

  .user-edit-footer {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    margin-top: -2px;
  }

  .user-edit-selector {
    display: inline-flex;
    align-items: center;
    min-width: 0;
  }

  .user-edit-actions {
    display: flex;
    align-items: center;
    justify-content: flex-end;
    gap: 2px;
    flex: 0 0 auto;
  }

  .edit-icon-btn {
    width: 24px;
    height: 24px;
    padding: 0;
    border: none;
    background: transparent;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    cursor: pointer;
    transition: transform 90ms ease, opacity 140ms ease;
  }

  .edit-icon-btn:active:not(:disabled) {
    transform: translateY(0.5px);
  }

  .edit-icon-btn:focus-visible {
    outline: 1px solid rgba(255, 255, 255, 0.25);
    outline-offset: -2px;
    border-radius: 4px;
  }

  .edit-icon-btn:disabled {
    opacity: 0.35;
    cursor: not-allowed;
  }

  .edit-icon-btn svg {
    width: 14px;
    height: 14px;
    overflow: visible;
  }

  .edit-icon-btn .groove {
    stroke: #52525b;
    stroke-width: 1.5;
    stroke-linecap: round;
    stroke-linejoin: round;
    filter: drop-shadow(0 -1px 0 rgba(0, 0, 0, 0.95))
      drop-shadow(0 0.75px 0 rgba(255, 255, 255, 0.2));
    transition: stroke 180ms ease, opacity 180ms ease, filter 180ms ease;
  }

  .edit-icon-btn .leds {
    stroke-width: 1.65;
    stroke-linecap: round;
    stroke-linejoin: round;
    opacity: 0;
    transition: opacity 180ms ease, filter 180ms ease;
  }

  /* Diagonal L = 7*sqrt(2) ~= 9.8995 -> 5 symmetric LED dots at 0..9.84 */
  .edit-icon-btn .leds-x {
    stroke-dasharray: 0.01 2.45;
  }

  /* Shaft L = 9.5 -> 5 symmetric LED dots at 0..9.44 */
  .edit-icon-btn .leds-shaft {
    stroke-dasharray: 0.01 2.35;
  }

  /* Arrowhead L = 8*sqrt(2) ~= 11.314 -> 5 symmetric LED dots including both tips and apex */
  .edit-icon-btn .leds-head {
    stroke-dasharray: 0.01 2.81;
  }

  .edit-icon-btn.save:is(:hover, :focus-visible):not(:disabled) .groove {
    stroke: #a1a1aa;
    opacity: 0.45;
    filter: drop-shadow(0 0 3px rgba(212, 212, 216, 0.4));
  }

  .edit-icon-btn.save:is(:hover, :focus-visible):not(:disabled) .leds {
    stroke: #f4f4f5;
    opacity: 1;
    filter: drop-shadow(0 0 2px rgba(244, 244, 245, 0.95))
      drop-shadow(0 0 7px rgba(212, 212, 216, 0.65));
  }

  .edit-icon-btn.cancel:is(:hover, :focus-visible):not(:disabled) .groove {
    stroke: #ef4444;
    opacity: 0.4;
    filter: drop-shadow(0 0 3px rgba(239, 68, 68, 0.45));
  }

  .edit-icon-btn.cancel:is(:hover, :focus-visible):not(:disabled) .leds {
    stroke: #fca5a5;
    opacity: 1;
    filter: drop-shadow(0 0 2px rgba(252, 165, 165, 0.95))
      drop-shadow(0 0 7px rgba(239, 68, 68, 0.75));
  }

  .msg-actions {
    display: flex;
    align-items: center;
    gap: 4px;
    opacity: 0;
    pointer-events: none;
    transition: opacity 140ms ease;
  }

  .user-actions {
    justify-content: flex-end;
  }

  .assistant-actions {
    justify-content: flex-start;
    margin-top: -2px;
  }

  .msg-action-btn.busy {
    animation: branch-pulse 900ms ease-in-out infinite;
  }

  @keyframes branch-pulse {
    0%, 100% { opacity: 1; }
    50% { opacity: 0.35; }
  }

  .branch-error {
    color: #fca5a5;
    font-size: 12px;
  }

  .msg-user-group:hover .msg-actions,
  .msg-user-group:focus-within .msg-actions,
  .msg-assistant:hover .msg-actions,
  .msg-assistant:focus-within .msg-actions,
  .msg-actions.copied,
  .msg-actions:has(.msg-action-btn.busy, .branch-error) {
    opacity: 1;
    pointer-events: auto;
  }

  .msg-action-btn {
    width: 24px;
    height: 24px;
    padding: 0;
    border: none;
    background: transparent;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    cursor: pointer;
    transition: transform 90ms ease, opacity 140ms ease;
  }

  .msg-action-btn:active:not(:disabled) {
    transform: translateY(0.5px);
  }

  .msg-action-btn:focus-visible {
    outline: 1px solid rgba(255, 255, 255, 0.25);
    outline-offset: -2px;
    border-radius: 4px;
  }

  .msg-action-btn:disabled {
    opacity: 0.35;
    cursor: not-allowed;
  }

  .msg-action-btn svg {
    width: 14px;
    height: 14px;
    overflow: visible;
  }

  .msg-action-btn .groove {
    stroke: #52525b;
    stroke-width: 1.5;
    stroke-linecap: round;
    stroke-linejoin: round;
    filter: drop-shadow(0 -1px 0 rgba(0, 0, 0, 0.95))
      drop-shadow(0 0.75px 0 rgba(255, 255, 255, 0.2));
    transition: stroke 180ms ease, opacity 180ms ease, filter 180ms ease;
  }

  .msg-action-btn .leds {
    stroke-width: 1.65;
    stroke-linecap: round;
    stroke-linejoin: round;
    opacity: 0;
    transition: opacity 180ms ease, stroke 180ms ease, filter 180ms ease;
  }

  /* Closed 8x8 rounded rect P ~= 29.42 -> 14 symmetric LED dots */
  .msg-action-btn .leds-copy-front {
    stroke-dasharray: 0.01 2.09;
  }

  /* Open back L-bracket L ~= 20.71 -> 11 LED dots at 0..20.60 */
  .msg-action-btn .leds-copy-back {
    stroke-dasharray: 0.01 2.05;
  }

  /* Open checkmark L ~= 13.27 -> 7 LED dots at 0..13.20 */
  .msg-action-btn .leds-check {
    stroke-dasharray: 0.01 2.19;
  }

  /* Closed pencil outline P ~= 31.95 -> 15 symmetric LED dots */
  .msg-action-btn .leds-edit {
    stroke-dasharray: 0.01 2.12;
  }

  /* Closed node circle r = 1.5, P ~= 9.42 -> 4 symmetric LED dots */
  .msg-action-btn .leds-branch-node {
    stroke-dasharray: 0.01 2.34;
  }

  /* Open vertical trunk L = 6.0 -> 4 LED dots at 0..5.97 */
  .msg-action-btn .leds-branch-trunk {
    stroke-dasharray: 0.01 1.98;
  }

  /* Open branch curve L ~= 8.66 -> 5 LED dots at 0..8.60 */
  .msg-action-btn .leds-branch-curve {
    stroke-dasharray: 0.01 2.14;
  }

  .msg-action-btn:is(:hover, :focus-visible):not(:disabled) .groove,
  .msg-action-btn.busy .groove {
    stroke: #a1a1aa;
    opacity: 0.45;
    filter: drop-shadow(0 0 3px rgba(212, 212, 216, 0.4));
  }

  .msg-action-btn:is(:hover, :focus-visible):not(:disabled) .leds,
  .msg-action-btn.busy .leds {
    stroke: #f4f4f5;
    opacity: 1;
    filter: drop-shadow(0 0 2px rgba(244, 244, 245, 0.95))
      drop-shadow(0 0 7px rgba(212, 212, 216, 0.65));
  }

  .msg-action-btn.copied .groove,
  .msg-action-btn.copied:is(:hover, :focus-visible):not(:disabled) .groove {
    stroke: #22c55e;
    opacity: 0.4;
    filter: drop-shadow(0 0 3px rgba(34, 197, 94, 0.45));
  }

  .msg-action-btn.copied .leds,
  .msg-action-btn.copied:is(:hover, :focus-visible):not(:disabled) .leds {
    stroke: #86efac;
    opacity: 1;
    filter: drop-shadow(0 0 2px rgba(134, 239, 172, 0.95))
      drop-shadow(0 0 7px rgba(34, 197, 94, 0.75));
  }

  .user-attachments {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
  }

  .user-att-thumb {
    padding: 0;
    border-radius: 8px;
    overflow: hidden;
    border: 1px solid rgba(255, 255, 255, 0.1);
    background: #0f0f12;
    cursor: zoom-in;
    transition: border-color 140ms ease, transform 100ms ease;
  }

  .user-att-thumb:hover {
    border-color: rgba(255, 255, 255, 0.28);
  }

  .user-att-thumb img {
    display: block;
    max-width: 220px;
    max-height: 160px;
    object-fit: cover;
  }

  .user-att-table {
    display: inline-flex;
    align-items: center;
    gap: 7px;
    max-width: 280px;
    padding: 6px 10px;
    border-radius: 8px;
    border: 1px solid rgba(255, 255, 255, 0.1);
    background: #141417;
    color: #e4e4e7;
    font: inherit;
    font-size: 12px;
    cursor: pointer;
    transition: border-color 140ms ease, background-color 140ms ease;
  }

  .user-att-table:hover {
    border-color: rgba(255, 255, 255, 0.24);
    background: #1c1c21;
  }

  .att-fmt {
    flex: 0 0 auto;
    padding: 1px 5px;
    border-radius: 4px;
    font-size: 9px;
    font-weight: 600;
    letter-spacing: 0.12em;
    border: 1px solid rgba(255, 255, 255, 0.08);
  }

  .att-fmt.fmt-tsv {
    color: #93c5fd;
    border-color: rgba(96, 165, 250, 0.28);
    background: rgba(96, 165, 250, 0.08);
  }

  .att-fmt.fmt-csv {
    color: #fcd34d;
    border-color: rgba(251, 191, 36, 0.28);
    background: rgba(251, 191, 36, 0.08);
  }

  .att-fmt.fmt-xlsx {
    color: #86efac;
    border-color: rgba(74, 222, 128, 0.28);
    background: rgba(74, 222, 128, 0.08);
  }

  .att-file-name {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .table-modal-backdrop {
    position: fixed;
    inset: 0;
    z-index: 65;
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 28px;
    background: rgba(9, 9, 11, 0.8);
    backdrop-filter: blur(6px);
  }

  .table-modal-dialog {
    width: min(1080px, 92vw);
    max-height: 86vh;
    border-radius: 12px;
    background: #141417;
    border: 1px solid rgba(255, 255, 255, 0.12);
    box-shadow: 0 24px 64px rgba(0, 0, 0, 0.8);
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }

  .table-modal-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 8px 12px;
    border-bottom: 1px solid rgba(255, 255, 255, 0.07);
    background-image: radial-gradient(
      circle 0.65px at 50% 50%,
      rgba(255, 255, 255, 0.07) 100%,
      transparent 100%
    );
    background-size: 7px 7px;
  }

  .table-modal-title {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 11px;
    font-weight: 600;
    letter-spacing: 0.1em;
    color: #d4d4d8;
  }

  .table-modal-close {
    width: 24px;
    height: 24px;
    border: none;
    border-radius: 6px;
    background: transparent;
    color: #71717a;
    font-size: 16px;
    line-height: 1;
    cursor: pointer;
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }

  .table-modal-close:hover {
    background: rgba(255, 255, 255, 0.06);
    color: #f4f4f5;
  }

  .table-modal-body {
    flex: 1 1 auto;
    min-height: 0;
    overflow: hidden;
  }

  .table-modal-status {
    padding: 32px 16px;
    text-align: center;
    font-size: 12.5px;
    color: #a1a1aa;
  }

  .table-modal-status.error {
    color: #fca5a5;
  }

  .tool-summary-row {
    display: flex;
    align-items: center;
    gap: 6px;
  }

  .tool-summary-row .tool-summary {
    flex: 1 1 auto;
    min-width: 0;
  }

  .user-text {
    margin: 0;
    font-size: 13.5px;
    line-height: 1.55;
    color: #e4e4e7;
    white-space: pre-wrap;
    word-break: break-word;
  }

  .user-ticket-chip {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    max-width: min(280px, 100%);
    height: 20px;
    margin: 0 1px;
    padding: 0 7px 0 6px;
    vertical-align: middle;
    border-radius: 6px;
    background: #1c1c20;
    border: 1px solid rgba(255, 255, 255, 0.08);
    box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.04);
    font: inherit;
    font-size: 12px;
    font-weight: 500;
    line-height: 18px;
    color: #e4e4e7;
    cursor: pointer;
    transition: background-color 140ms ease, border-color 140ms ease, color 140ms ease;
  }

  .user-ticket-chip:is(:hover, :focus-visible) {
    outline: none;
    background: #25252b;
    border-color: rgba(255, 255, 255, 0.16);
    color: #fafafa;
  }

  .user-chip-dot {
    width: 6px;
    height: 6px;
    flex: 0 0 auto;
    border-radius: 50%;
    background: var(--st-color, #71717a);
    box-shadow: 0 0 5px var(--st-glow, transparent);
  }

  .user-chip-label {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .user-tool-chip {
    display: inline-flex;
    align-items: center;
    max-width: min(240px, 100%);
    height: 20px;
    margin: 0 1px;
    padding: 0 7px;
    vertical-align: middle;
    border-radius: 6px;
    background: #1c1c20;
    border: 1px solid rgba(255, 255, 255, 0.08);
    box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.04);
    font: inherit;
    font-size: 12px;
    font-weight: 500;
    line-height: 18px;
    color: #e4e4e7;
  }

  .msg-assistant {
    align-self: stretch;
    display: flex;
    flex-direction: column;
    gap: 10px;
    border-radius: 10px;
    transition: box-shadow 260ms ease, background-color 260ms ease;
  }

  .msg-assistant.jump-highlight {
    background-color: rgba(255, 255, 255, 0.03);
    box-shadow: 0 0 0 1px rgba(228, 228, 231, 0.18);
  }

  .msg-assistant.streaming {
    animation: msg-in 200ms cubic-bezier(0.22, 1, 0.36, 1) forwards;
  }

  @keyframes msg-in {
    from {
      opacity: 0;
      transform: translateY(6px);
    }
    to {
      opacity: 1;
      transform: translateY(0);
    }
  }

  .assistant-meta {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 10px;
    font-weight: 500;
    letter-spacing: 0.12em;
    user-select: none;
  }

  .meta-sep {
    color: #3f3f46;
  }

  .meta-model {
    color: #a1a1aa;
  }

  .meta-time {
    margin-left: 4px;
    color: #52525b;
    letter-spacing: 0.04em;
  }

  .meta-stopped {
    margin-left: 4px;
    padding: 1px 6px;
    border-radius: 4px;
    background: rgba(161, 161, 170, 0.1);
    border: 1px solid rgba(161, 161, 170, 0.18);
    color: #a1a1aa;
    font-size: 9px;
    letter-spacing: 0.12em;
  }

  @keyframes pulse {
    0%, 100% {
      opacity: 0.35;
    }
    50% {
      opacity: 1;
    }
  }

  .thinking-content {
    align-self: stretch;
    margin-top: 8px;
    padding-left: 10px;
    border-left: 1px solid rgba(255, 255, 255, 0.08);
  }

  .thinking-body {
    margin: 0;
    font-family: inherit;
    font-size: 12px;
    line-height: 1.5;
    color: #71717a;
    white-space: pre-wrap;
    word-break: break-word;
  }

  .tool-group {
    width: 100%;
    display: flex;
    flex-direction: column;
    align-items: flex-start;
  }

  /* Boxless etched text style matching ProjectSelector's carved-metal aesthetic. */
  .tool-group-trigger {
    padding: 2px 2px;
    border: none;
    background: transparent;
    display: inline-flex;
    align-items: center;
    gap: 8px;
    cursor: pointer;
    font: inherit;
    font-size: 12.5px;
    font-weight: 500;
    letter-spacing: 0.02em;
    color: #5a5a66;
    text-shadow:
      0 -1px 0 rgba(0, 0, 0, 0.95),
      0 0.75px 0 rgba(255, 255, 255, 0.13);
    user-select: none;
    transition: color 160ms ease, text-shadow 160ms ease;
  }

  .tool-group-trigger.running {
    color: #8b8b98;
  }

  .tool-group-trigger:is(:hover, :focus-visible, .expanded) {
    outline: none;
    color: #e4e4e7;
    text-shadow:
      0 0 3px rgba(228, 228, 231, 0.32),
      0 0 7px rgba(161, 161, 170, 0.16);
  }

  .tool-group-dot {
    width: 5px;
    height: 5px;
    flex: 0 0 auto;
    border-radius: 50%;
    background: #101013;
    box-shadow:
      inset 0 1px 1px rgba(0, 0, 0, 0.9),
      0 0.75px 0 rgba(255, 255, 255, 0.12);
    transition: background-color 160ms ease, box-shadow 160ms ease;
  }

  .tool-group-dot.running {
    background: #60a5fa;
    box-shadow: 0 0 6px rgba(96, 165, 250, 0.75);
    animation: pulse 1s ease-in-out infinite;
  }

  .tool-group-trigger:is(:hover, :focus-visible, .expanded) .tool-group-dot:not(.running) {
    background: #e4e4e7;
    box-shadow:
      0 0 3px rgba(228, 228, 231, 0.52),
      0 0 6px rgba(161, 161, 170, 0.24);
  }

  .tool-group-text {
    display: inline-flex;
    align-items: baseline;
    gap: 5px;
  }

  .tool-group-count {
    display: inline-block;
    font-variant-numeric: tabular-nums;
    animation: count-tick 180ms cubic-bezier(0.22, 1, 0.36, 1);
  }

  @keyframes count-tick {
    from {
      opacity: 0.45;
      transform: translateY(-2px);
    }
    to {
      opacity: 1;
      transform: translateY(0);
    }
  }

  .tool-group-chevron {
    width: 11px;
    height: 11px;
    flex: 0 0 auto;
    opacity: 0.65;
    transform: rotate(0deg);
    transition: transform 220ms cubic-bezier(0.22, 1, 0.36, 1), opacity 180ms ease;
  }

  .tool-group-chevron.open {
    transform: rotate(90deg);
    opacity: 0.95;
  }

  .tool-group-items {
    align-self: stretch;
    margin-top: 8px;
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding-left: 10px;
    border-left: 1px solid rgba(255, 255, 255, 0.08);
  }

  .tool-group-items .tool-card + .tool-card {
    margin-top: 0;
  }

  .tool-card + .tool-card {
    margin-top: -4px;
  }

  .tool-card {
    border-radius: 8px;
    background: #141417;
    border: 1px solid #09090b;
    box-shadow:
      inset 0 1px 3px rgba(0, 0, 0, 0.45),
      0 1px 0 rgba(255, 255, 255, 0.05);
    overflow: hidden;
  }

  .tool-summary {
    width: 100%;
    padding: 7px 11px;
    border: none;
    background: transparent;
    display: flex;
    align-items: center;
    gap: 8px;
    font: inherit;
    font-size: 11.5px;
    text-align: left;
    color: #a1a1aa;
    cursor: default;
    user-select: none;
    transition: background-color 140ms ease;
  }

  .tool-summary.expandable {
    cursor: pointer;
  }

  .tool-summary.expandable:hover {
    background: rgba(255, 255, 255, 0.025);
  }

  .tool-output-wrap {
    overflow: hidden;
  }

  .tool-dot {
    width: 5px;
    height: 5px;
    flex: 0 0 auto;
    border-radius: 50%;
    background: #4ade80;
    box-shadow: 0 0 4px rgba(74, 222, 128, 0.45);
  }

  .tool-dot.running {
    background: #60a5fa;
    box-shadow: 0 0 6px rgba(96, 165, 250, 0.75);
    animation: pulse 1s ease-in-out infinite;
  }

  .tool-name {
    font-weight: 500;
    color: #d4d4d8;
    flex: 0 0 auto;
  }

  .tool-arg {
    flex: 1 1 auto;
    min-width: 0;
    color: #71717a;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .tool-dur {
    flex: 0 0 auto;
    font-size: 10.5px;
    color: #52525b;
  }

  .tool-output {
    margin: 0;
    padding: 8px 11px 10px;
    border-top: 1px solid rgba(255, 255, 255, 0.05);
    max-height: 180px;
    overflow: auto;
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    font-size: 11px;
    line-height: 1.45;
    color: #a1a1aa;
    white-space: pre-wrap;
    word-break: break-word;
  }

  .assistant-body {
    font-size: 14px;
    line-height: 1.65;
    color: #e4e4e7;
    word-break: break-word;
  }

  .md :global(> :first-child) {
    margin-top: 0;
  }

  .md :global(> :last-child) {
    margin-bottom: 0;
  }

  .md :global(p) {
    margin: 0 0 10px;
  }

  .md :global(h1),
  .md :global(h2),
  .md :global(h3),
  .md :global(h4) {
    margin: 16px 0 8px;
    font-weight: 600;
    letter-spacing: -0.01em;
    color: #f4f4f5;
  }

  .md :global(h1) {
    font-size: 18px;
  }

  .md :global(h2) {
    font-size: 16px;
  }

  .md :global(h3) {
    font-size: 14.5px;
  }

  .md :global(ul),
  .md :global(ol) {
    margin: 0 0 10px;
    padding-left: 20px;
  }

  .md :global(li) {
    margin: 3px 0;
  }

  .md :global(strong) {
    color: #f4f4f5;
    font-weight: 600;
  }

  .md :global(a) {
    color: #60a5fa;
    text-decoration: none;
    border-bottom: 1px solid rgba(96, 165, 250, 0.35);
  }

  .md :global(a:hover) {
    color: #93c5fd;
    border-bottom-color: rgba(147, 197, 253, 0.7);
  }

  .md :global(blockquote) {
    margin: 10px 0;
    padding: 4px 0 4px 12px;
    border-left: 2px solid #3f3f46;
    color: #a1a1aa;
  }

  .md :global(hr) {
    margin: 14px 0;
    border: none;
    border-top: 1px solid rgba(255, 255, 255, 0.08);
  }

  .md :global(table) {
    width: 100%;
    margin: 10px 0;
    border-collapse: collapse;
    font-size: 12.5px;
  }

  .md :global(th),
  .md :global(td) {
    padding: 6px 10px;
    border: 1px solid rgba(255, 255, 255, 0.08);
    text-align: left;
  }

  .md :global(th) {
    background: #141417;
    color: #d4d4d8;
    font-weight: 500;
  }

  /* Inline code pill etched into the panel. */
  .md :global(:not(pre) > code) {
    padding: 1.5px 6px;
    border-radius: 5px;
    background: #141417;
    border: 1px solid rgba(255, 255, 255, 0.07);
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    font-size: 12.5px;
    color: #93c5fd;
  }

  /* Recessed hardware code block with language strip and syntax coloring. */
  .md :global(.md-code-block) {
    margin: 10px 0;
    border-radius: 10px;
    background: #121215;
    border: 1px solid #09090b;
    box-shadow:
      inset 0 2px 5px rgba(0, 0, 0, 0.55),
      0 1px 0 rgba(255, 255, 255, 0.07);
    overflow: hidden;
  }

  .md :global(.md-code-head) {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 4px 8px 4px 12px;
    border-bottom: 1px solid rgba(255, 255, 255, 0.06);
    background-image: radial-gradient(circle 0.65px at 50% 50%, rgba(255, 255, 255, 0.07) 100%, transparent 100%);
    background-size: 7px 7px;
    font-size: 9.5px;
    font-weight: 500;
    letter-spacing: 0.14em;
    color: #71717a;
    user-select: none;
  }

  .md :global(.md-code-lang) {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .md :global(.md-code-copy) {
    width: 24px;
    height: 24px;
    padding: 0;
    border-radius: 6px;
    border: 1px solid transparent;
    background: transparent;
    color: #71717a;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    cursor: pointer;
    transition: background-color 140ms ease, border-color 140ms ease, color 140ms ease;
  }

  .md :global(.md-code-copy svg) {
    width: 13px;
    height: 13px;
  }

  .md :global(.md-code-copy .md-check-icon) {
    display: none;
  }

  .md :global(.md-code-copy.copied .md-copy-icon) {
    display: none;
  }

  .md :global(.md-code-copy.copied .md-check-icon) {
    display: block;
  }

  .md :global(.md-code-copy:hover),
  .md :global(.md-code-copy:focus-visible) {
    outline: none;
    background: rgba(255, 255, 255, 0.06);
    border-color: rgba(255, 255, 255, 0.1);
    color: #e4e4e7;
  }

  .md :global(.md-code-copy.copied) {
    color: #86efac;
  }

  .md :global(.md-pre) {
    margin: 0;
    padding: 12px 14px;
    overflow-x: auto;
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    font-size: 12.5px;
    line-height: 1.55;
    color: #e4e4e7;
  }

  .md :global(.md-pre::-webkit-scrollbar) {
    height: 6px;
  }

  .md :global(.md-pre::-webkit-scrollbar-thumb) {
    background: #27272a;
    border-radius: 3px;
  }

  /* Refined dark hardware syntax palette for highlight.js tokens. */
  .md :global(.hljs-comment),
  .md :global(.hljs-quote) {
    color: #63636e;
    font-style: italic;
  }

  .md :global(.hljs-keyword),
  .md :global(.hljs-selector-tag),
  .md :global(.hljs-meta .hljs-keyword),
  .md :global(.hljs-doctag) {
    color: #c084fc;
  }

  .md :global(.hljs-string),
  .md :global(.hljs-regexp),
  .md :global(.hljs-addition),
  .md :global(.hljs-attribute),
  .md :global(.hljs-meta .hljs-string) {
    color: #86efac;
  }

  .md :global(.hljs-number),
  .md :global(.hljs-literal),
  .md :global(.hljs-variable.constant_),
  .md :global(.hljs-symbol),
  .md :global(.hljs-bullet) {
    color: #fb923c;
  }

  .md :global(.hljs-title),
  .md :global(.hljs-title.function_),
  .md :global(.hljs-section) {
    color: #60a5fa;
  }

  .md :global(.hljs-type),
  .md :global(.hljs-title.class_),
  .md :global(.hljs-built_in),
  .md :global(.hljs-class .hljs-title) {
    color: #fcd34d;
  }

  .md :global(.hljs-attr),
  .md :global(.hljs-property),
  .md :global(.hljs-variable),
  .md :global(.hljs-template-variable),
  .md :global(.hljs-params) {
    color: #93c5fd;
  }

  .md :global(.hljs-tag),
  .md :global(.hljs-name),
  .md :global(.hljs-deletion) {
    color: #f87171;
  }

  .md :global(.hljs-punctuation),
  .md :global(.hljs-operator) {
    color: #a1a1aa;
  }

  .stream-cursor {
    display: inline-block;
    width: 6px;
    height: 14px;
    margin-left: 2px;
    vertical-align: -2px;
    border-radius: 1px;
    background: #60a5fa;
    box-shadow: 0 0 6px rgba(96, 165, 250, 0.65);
    animation: blink 0.9s steps(2, end) infinite;
  }

  @keyframes blink {
    0%, 49% {
      opacity: 0.9;
    }
    50%, 100% {
      opacity: 0.15;
    }
  }

  /* Five-dot Nothing-inspired LED wave indicating the thread is actively running. */
  .stream-dots {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 8px 4px 4px;
    user-select: none;
  }

  .stream-dots span {
    position: relative;
    flex: 0 0 auto;
    width: 5px;
    height: 5px;
    border-radius: 50%;
    background: #f4f4f5;
    opacity: 0.24;
    animation: dot-bounce 1.35s cubic-bezier(0.37, 0, 0.63, 1) infinite;
    animation-delay: var(--dot-delay, 0s);
  }

  .stream-dots span::after {
    content: '';
    position: absolute;
    inset: 0;
    border-radius: 50%;
    box-shadow:
      0 0 4px rgba(244, 244, 245, 0.5),
      0 0 8px rgba(212, 212, 216, 0.22);
    opacity: 0;
    pointer-events: none;
    animation: dot-glow 1.35s cubic-bezier(0.37, 0, 0.63, 1) infinite;
    animation-delay: var(--dot-delay, 0s);
  }

  .stream-dots span:nth-child(2) {
    --dot-delay: 0.11s;
  }

  .stream-dots span:nth-child(3) {
    --dot-delay: 0.22s;
  }

  .stream-dots span:nth-child(4) {
    --dot-delay: 0.33s;
  }

  .stream-dots span:nth-child(5) {
    --dot-delay: 0.44s;
  }

  @keyframes dot-bounce {
    0%, 44%, 100% {
      transform: translateY(0);
      opacity: 0.24;
    }
    22% {
      transform: translateY(-5px);
      opacity: 1;
    }
  }

  @keyframes dot-glow {
    0%, 44%, 100% {
      opacity: 0;
    }
    22% {
      opacity: 1;
    }
  }

  @media (prefers-reduced-motion: reduce) {
    .stream-dots span {
      animation: pulse 1.2s ease-in-out infinite;
    }

    .stream-dots span::after {
      animation: none;
      opacity: 0.35;
    }
  }

  .approvals-list {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .approval-card {
    padding: 10px 12px;
    border-radius: 10px;
    background: #141417;
    border: 1px solid rgba(255, 255, 255, 0.08);
    box-shadow: inset 0 2px 5px rgba(0, 0, 0, 0.55);
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
  }

  .approval-copy {
    display: flex;
    flex-direction: column;
    gap: 2px;
    min-width: 0;
  }

  .approval-label {
    font-size: 9.5px;
    font-weight: 600;
    letter-spacing: 0.12em;
    color: #fb923c;
  }

  .approval-title {
    font-size: 12.5px;
    font-weight: 500;
    color: #e4e4e7;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .approval-actions {
    display: flex;
    align-items: center;
    gap: 6px;
    flex: 0 0 auto;
  }

  .approval-btn {
    height: 24px;
    padding: 0 10px;
    border-radius: 6px;
    background: #18181c;
    border: 1px solid rgba(255, 255, 255, 0.08);
    font-size: 10px;
    font-weight: 600;
    letter-spacing: 0.11em;
    cursor: pointer;
    transition: color 140ms ease, text-shadow 140ms ease, border-color 140ms ease;
  }

  .approval-btn.accept {
    color: #4ade80;
  }

  .approval-btn.accept:hover {
    color: #86efac;
    border-color: rgba(74, 222, 128, 0.35);
    text-shadow: 0 0 6px rgba(74, 222, 128, 0.6);
  }

  .approval-btn.deny {
    color: #f87171;
  }

  .approval-btn.deny:hover {
    color: #fca5a5;
    border-color: rgba(248, 113, 113, 0.35);
    text-shadow: 0 0 6px rgba(248, 113, 113, 0.6);
  }

  .assistant-error {
    margin: 0;
    font-size: 12.5px;
    line-height: 1.5;
    color: #fca5a5;
  }

  .assistant-stopped {
    margin: 0;
    font-size: 12px;
    font-style: italic;
    color: #71717a;
  }

  /* Recessed live working checklist card. */
  .checklist-card {
    border-radius: 10px;
    background: #141417;
    border: 1px solid #09090b;
    box-shadow:
      inset 0 2px 5px rgba(0, 0, 0, 0.5),
      0 1px 0 rgba(255, 255, 255, 0.06);
    overflow: hidden;
  }

  .checklist-head {
    width: 100%;
    padding: 7px 12px;
    border: none;
    background-color: transparent;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    font: inherit;
    text-align: left;
    cursor: pointer;
    background-image: radial-gradient(
      circle 0.65px at 50% 50%,
      rgba(255, 255, 255, 0.07) 100%,
      transparent 100%
    );
    background-size: 7px 7px;
    user-select: none;
    transition: background-color 140ms ease;
  }

  .checklist-head:hover {
    background-color: rgba(255, 255, 255, 0.025);
  }

  .checklist-head:focus-visible {
    outline: none;
    box-shadow: inset 0 0 0 1px rgba(255, 255, 255, 0.18);
  }

  .checklist-head-left {
    display: flex;
    align-items: center;
    gap: 7px;
    min-width: 0;
    flex: 1 1 auto;
  }

  .checklist-head-right {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    flex: 0 0 auto;
  }

  .checklist-done-check {
    width: 11px;
    height: 11px;
    color: #4ade80;
    flex: 0 0 auto;
  }

  .checklist-title {
    flex: 0 0 auto;
    font-size: 9.5px;
    font-weight: 600;
    letter-spacing: 0.14em;
    color: #a1a1aa;
  }

  .checklist-summary {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 11.5px;
    color: #d4d4d8;
  }

  .checklist-count {
    font-size: 10px;
    font-weight: 600;
    letter-spacing: 0.08em;
    font-variant-numeric: tabular-nums;
    color: #71717a;
  }

  .checklist-count.complete {
    color: #86efac;
  }

  .checklist-chevron {
    width: 11px;
    height: 11px;
    color: #71717a;
    flex: 0 0 auto;
    transition:
      transform 180ms cubic-bezier(0.22, 1, 0.36, 1),
      color 140ms ease;
  }

  .checklist-chevron.open {
    transform: rotate(90deg);
  }

  .checklist-head:hover .checklist-chevron,
  .checklist-head:focus-visible .checklist-chevron {
    color: #d4d4d8;
  }

  .checklist-track {
    height: 2px;
    background: rgba(255, 255, 255, 0.05);
    overflow: hidden;
  }

  .checklist-fill {
    height: 100%;
    background: #4ade80;
    box-shadow: 0 0 6px rgba(74, 222, 128, 0.5);
    transition: width 220ms cubic-bezier(0.22, 1, 0.36, 1);
  }

  .checklist-body {
    overflow: hidden;
  }

  .checklist-items {
    list-style: none;
    margin: 0;
    padding: 9px 12px 10px;
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .checklist-item {
    display: flex;
    align-items: flex-start;
    gap: 8px;
    font-size: 12.5px;
    line-height: 1.45;
    color: #a1a1aa;
  }

  .checklist-item.in-progress {
    color: #f4f4f5;
  }

  .checklist-item.completed {
    color: #71717a;
  }

  .checklist-item.cancelled {
    color: #52525b;
    text-decoration: line-through;
  }

  .checklist-icon {
    width: 14px;
    height: 18px;
    flex: 0 0 auto;
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }

  .checklist-icon svg {
    width: 12px;
    height: 12px;
    color: #4ade80;
  }

  .checklist-pulse-dot {
    width: 6px;
    height: 6px;
    flex: 0 0 auto;
    border-radius: 50%;
    background: #60a5fa;
    box-shadow: 0 0 7px rgba(96, 165, 250, 0.85);
    animation: pulse 1s ease-in-out infinite;
  }

  .checklist-card:not(.streaming) .checklist-pulse-dot {
    animation: none;
  }

  .checklist-pending-ring {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    border: 1.5px solid #3f3f46;
  }

  .checklist-cancel-x {
    font-size: 12px;
    line-height: 1;
    color: #52525b;
  }

  .checklist-text {
    flex: 1 1 auto;
    min-width: 0;
    word-break: break-word;
  }
</style>
