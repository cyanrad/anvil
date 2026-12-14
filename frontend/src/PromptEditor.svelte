<script lang="ts">
  import { onMount } from 'svelte';
  import type { Ticket } from '../bindings/steel/internal/store/models.js';
  import { STATUS_COLUMNS } from './taskMeta.js';
  import { findMentionTrigger, mentionCandidates } from './ticketMentions.js';
  import {
    findHashToolById,
    findHashToolTrigger,
    HASH_TOOL_PATTERN,
    hashToolCandidates,
    type HashToolOption,
  } from './toolMentions.js';
  import {
    CHIP_CLASS,
    TOOL_CHIP_CLASS,
    isAnyChipNode,
    serializePrompt,
  } from './promptSerialize.js';

  let {
    tickets,
    text = $bindable(''),
    ticketIds = $bindable([]),
    rows = 7,
    compact = false,
    disabled = false,
    dropUp = false,
    ariaLabel = 'Prompt',
    onSubmit,
    onInspectTicket,
    onAttachImages,
  }: {
    tickets: Ticket[];
    text?: string;
    ticketIds?: string[];
    rows?: number;
    compact?: boolean;
    disabled?: boolean;
    /** Open the @ menu above the composer instead of below the caret (used when docked at the bottom). */
    dropUp?: boolean;
    ariaLabel?: string;
    onSubmit: () => void;
    onInspectTicket?: (ticket: Ticket) => void;
    onAttachImages?: (files: File[]) => void;
  } = $props();

  let editorEl: HTMLDivElement;
  let wrapEl: HTMLDivElement;

  interface MentionState {
    kind: 'ticket' | 'tool';
    node: Text;
    atIndex: number;
    query: string;
    left: number;
    top: number;
  }

  let mention = $state<MentionState | null>(null);
  let activeIndex = $state(0);
  // An Escape-dismissed trigger stays closed until the user starts a different one.
  let dismissed: { kind: 'ticket' | 'tool'; node: Text; atIndex: number } | null = null;

  const ticketCandidates = $derived(
    mention?.kind === 'ticket' ? mentionCandidates(tickets, mention.query) : [],
  );
  const toolCandidates = $derived(
    mention?.kind === 'tool' ? hashToolCandidates(mention.query) : [],
  );
  const candidateCount = $derived(
    mention?.kind === 'tool' ? toolCandidates.length : ticketCandidates.length,
  );
  // Close when a multi-word query stops matching so plain prose after '@' or '#' is not hijacked.
  const menuOpen = $derived(
    mention !== null && (candidateCount > 0 || !/\s/.test(mention.query)),
  );

  const statusMeta = (status: string) =>
    STATUS_COLUMNS.find((c) => c.value === status) ?? STATUS_COLUMNS[0];

  const ANY_CHIP_SELECTOR = `.${CHIP_CLASS}, .${TOOL_CHIP_CLASS}`;

  // Chips are atomic, non-editable inline nodes that the user deletes like a single character.
  const isChip = (node: Node | null | undefined): node is HTMLElement =>
    node instanceof HTMLElement && isAnyChipNode(node);

  const chips = (): HTMLElement[] =>
    editorEl ? Array.from(editorEl.querySelectorAll<HTMLElement>(`.${CHIP_CLASS}`)) : [];

  const paintChip = (chip: HTMLElement, ticket: Ticket | undefined): boolean => {
    if (!ticket) {
      chip.classList.add('missing');
      return false;
    }
    const sm = statusMeta(ticket.status);
    chip.classList.remove('missing');
    chip.style.setProperty('--st-color', sm.color);
    chip.style.setProperty('--st-glow', sm.glow);
    chip.title = `${ticket.title} - ${sm.label} (click to edit)`;
    let titleChanged = false;
    if (chip.dataset.ticketTitle !== ticket.title) {
      chip.dataset.ticketTitle = ticket.title;
      const label = chip.querySelector<HTMLElement>('.chip-label');
      if (label) label.textContent = ticket.title;
      titleChanged = true;
    }
    return titleChanged;
  };

  const createChip = (ticket: Ticket): HTMLSpanElement => {
    const span = document.createElement('span');
    span.className = CHIP_CLASS;
    span.contentEditable = 'false';
    span.dataset.ticketId = ticket.id;
    span.dataset.ticketTitle = ticket.title;
    const dot = document.createElement('span');
    dot.className = 'chip-dot';
    const label = document.createElement('span');
    label.className = 'chip-label';
    label.textContent = ticket.title;
    span.append(dot, label);
    return span;
  };

  const createToolChip = (tool: HashToolOption): HTMLSpanElement => {
    const span = document.createElement('span');
    span.className = TOOL_CHIP_CLASS;
    span.contentEditable = 'false';
    span.dataset.toolId = tool.id;
    span.dataset.toolToken = tool.token;
    span.style.setProperty('--tool-color', tool.accentColor);
    span.style.setProperty('--tool-glow', tool.accentGlow);
    span.title = `${tool.token} - ${tool.description}`;
    const dot = document.createElement('span');
    dot.className = 'tool-chip-dot';
    const label = document.createElement('span');
    label.className = 'tool-chip-label';
    label.textContent = tool.token;
    span.append(dot, label);
    return span;
  };

  // execCommand('insertHTML') re-parses markup, so the chip is tagged with a nonce to find and paint it afterwards.
  const chipHTML = (ticket: Ticket, nonce: string): string => {
    const span = createChip(ticket);
    span.dataset.nonce = nonce;
    return span.outerHTML;
  };

  const toolChipHTML = (tool: HashToolOption, nonce: string): string => {
    const span = createToolChip(tool);
    span.dataset.nonce = nonce;
    return span.outerHTML;
  };

  const sync = (): void => {
    text = serializePrompt(editorEl);
    // Chromium leaves placeholder <br>/<div> nodes after deleting everything; drop them so the placeholder returns.
    if (text === '' && editorEl.hasChildNodes() && !editorEl.querySelector(ANY_CHIP_SELECTOR)) {
      editorEl.replaceChildren();
    }
    const ids = [...new Set(chips().map((c) => c.dataset.ticketId ?? '').filter(Boolean))];
    if (ids.join() !== ticketIds.join()) ticketIds = ids;
  };

  const selectionRange = (): Range | null => {
    const sel = window.getSelection();
    if (!sel || sel.rangeCount === 0) return null;
    const range = sel.getRangeAt(0);
    return editorEl.contains(range.startContainer) ? range : null;
  };

  const evaluateMention = (): void => {
    const range = selectionRange();
    const node = range?.startContainer;
    if (!range || !range.collapsed || !(node instanceof Text) || document.activeElement !== editorEl) {
      mention = null;
      return;
    }
    const before = node.data.slice(0, range.startOffset);
    const ticketTrigger = findMentionTrigger(before);
    const toolTrigger = findHashToolTrigger(before);
    let kind: 'ticket' | 'tool' | null = null;
    let trigger: { atIndex: number; query: string } | null = null;
    if (ticketTrigger && toolTrigger) {
      if (toolTrigger.atIndex > ticketTrigger.atIndex) {
        kind = 'tool';
        trigger = toolTrigger;
      } else {
        kind = 'ticket';
        trigger = ticketTrigger;
      }
    } else if (toolTrigger) {
      kind = 'tool';
      trigger = toolTrigger;
    } else if (ticketTrigger) {
      kind = 'ticket';
      trigger = ticketTrigger;
    }
    if (!trigger || !kind || (dismissed?.kind === kind && dismissed?.node === node && dismissed.atIndex === trigger.atIndex)) {
      mention = null;
      return;
    }
    dismissed = null;

    // Anchor the menu to the '@' or '#' glyph, clamped inside the composer.
    const at = document.createRange();
    at.setStart(node, trigger.atIndex);
    at.setEnd(node, trigger.atIndex + 1);
    const atRect = at.getBoundingClientRect();
    const wrapRect = wrapEl.getBoundingClientRect();
    const menuWidth = 300;
    const left = Math.max(8, Math.min(atRect.left - wrapRect.left - 10, wrapRect.width - menuWidth - 8));
    // Docked: float clear above the whole well. Centered: drop just below the trigger line.
    const top = dropUp ? -10 : atRect.bottom - wrapRect.top + 6;

    const sameTrigger = mention?.kind === kind && mention?.node === node && mention.atIndex === trigger.atIndex;
    if (!sameTrigger || mention?.query !== trigger.query) activeIndex = 0;
    mention = { kind, node, atIndex: trigger.atIndex, query: trigger.query, left, top };
  };

  const placeCaret = (node: Node, offset: number): void => {
    const sel = window.getSelection();
    if (!sel) return;
    const r = document.createRange();
    r.setStart(node, offset);
    r.collapse(true);
    sel.removeAllRanges();
    sel.addRange(r);
  };

  const decorateInserted = (nonce: string): HTMLElement | null => {
    const chip = editorEl.querySelector<HTMLElement>(`[data-nonce="${nonce}"]`);
    if (!chip) return null;
    delete chip.dataset.nonce;
    if (chip.classList.contains(TOOL_CHIP_CLASS)) {
      const tool = findHashToolById(chip.dataset.toolId);
      if (tool) {
        chip.style.setProperty('--tool-color', tool.accentColor);
        chip.style.setProperty('--tool-glow', tool.accentGlow);
        chip.title = `${tool.token} - ${tool.description}`;
      }
      return chip;
    }
    paintChip(chip, tickets.find((t) => t.id === chip.dataset.ticketId));
    return chip;
  };

  const nextNonce = (): string => Math.random().toString(36).slice(2, 10);

  const insertMentionHTML = (html: string, nonce: string): void => {
    const current = mention;
    if (!current || !current.node.isConnected) return;
    const range = selectionRange();
    const caret = range && range.startContainer === current.node ? range.startOffset : current.node.length;

    // Select "@query" / "#query" and replace it through execCommand so the edit stays on the native undo stack.
    const sel = window.getSelection();
    if (!sel) return;
    const r = document.createRange();
    r.setStart(current.node, current.atIndex);
    r.setEnd(current.node, caret);
    sel.removeAllRanges();
    sel.addRange(r);

    const following = current.node.data.charAt(caret);
    const needsSpace = following === '' || !/\s/.test(following);
    document.execCommand('insertHTML', false, html + (needsSpace ? ' ' : ''));
    const chip = decorateInserted(nonce);
    // Step over the existing whitespace so typing continues after the chip.
    const after = chip?.nextSibling;
    if (!needsSpace && after instanceof Text) placeCaret(after, 1);
    mention = null;
    sync();
  };

  const selectCandidate = (ticket: Ticket): void => {
    const nonce = nextNonce();
    insertMentionHTML(chipHTML(ticket, nonce), nonce);
  };

  const selectToolCandidate = (tool: HashToolOption): void => {
    const nonce = nextNonce();
    insertMentionHTML(toolChipHTML(tool, nonce), nonce);
  };

  // Returns the chip directly next to a collapsed caret, skipping empty text nodes.
  const adjacentChip = (backward: boolean): HTMLElement | null => {
    const range = selectionRange();
    if (!range || !range.collapsed) return null;
    let { startContainer: node, startOffset: offset } = range;
    // Chromium can park the caret inside a chip (e.g. after Home on a line starting with one);
    // treat that as the boundary right before or after the chip.
    const host = node instanceof Element ? node.closest(ANY_CHIP_SELECTOR) : node.parentElement?.closest(ANY_CHIP_SELECTOR);
    if (host && host.parentNode) {
      const index = Array.prototype.indexOf.call(host.parentNode.childNodes, host);
      node = host.parentNode;
      offset = range.startOffset === 0 && (range.startContainer === host || range.startContainer === host.firstChild) ? index : index + 1;
    }
    let sibling: Node | null;
    if (node instanceof Text) {
      if (backward ? offset > 0 : offset < node.length) return null;
      sibling = backward ? node.previousSibling : node.nextSibling;
    } else {
      sibling = backward ? node.childNodes[offset - 1] ?? null : node.childNodes[offset] ?? null;
    }
    while (sibling instanceof Text && sibling.length === 0) {
      sibling = backward ? sibling.previousSibling : sibling.nextSibling;
    }
    return isChip(sibling) ? sibling : null;
  };

  const deleteChip = (chip: HTMLElement): void => {
    const line = chip.parentElement;
    const aloneInLine =
      line !== null &&
      line !== editorEl &&
      Array.from(line.childNodes).every((n) => n === chip || n instanceof HTMLBRElement || (n instanceof Text && n.length === 0));
    if (aloneInLine) {
      // Chromium would collapse the now-empty line into the previous one; keep it open with a placeholder <br>.
      chip.replaceWith(document.createElement('br'));
      placeCaret(line, 0);
    } else {
      // execCommand keeps the removal on the native undo stack so Ctrl+Z brings the chip back.
      const sel = window.getSelection();
      if (!sel) return;
      const r = document.createRange();
      r.selectNode(chip);
      sel.removeAllRanges();
      sel.addRange(r);
      document.execCommand('delete');
    }
    sync();
  };

  const handleKeydown = (e: KeyboardEvent): void => {
    if (e.isComposing) return;

    if (menuOpen && mention) {
      const count = candidateCount;
      if (e.key === 'ArrowDown' && count > 0) {
        e.preventDefault();
        activeIndex = (activeIndex + 1) % count;
        return;
      }
      if (e.key === 'ArrowUp' && count > 0) {
        e.preventDefault();
        activeIndex = (activeIndex - 1 + count) % count;
        return;
      }
      if ((e.key === 'Enter' || e.key === 'Tab') && !e.shiftKey && !e.ctrlKey && count > 0) {
        e.preventDefault();
        const idx = Math.min(activeIndex, count - 1);
        if (mention.kind === 'tool') {
          selectToolCandidate(toolCandidates[idx]);
        } else {
          selectCandidate(ticketCandidates[idx]);
        }
        return;
      }
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        dismissed = { kind: mention.kind, node: mention.node, atIndex: mention.atIndex };
        mention = null;
        return;
      }
    }

    if (e.key === 'Enter') {
      e.preventDefault();
      if ((e.shiftKey || e.ctrlKey) && !e.metaKey) {
        // Paragraph blocks (not "\n" text) give Chromium a caret stop before a chip that starts a line.
        document.execCommand('insertParagraph');
        sync();
      } else {
        onSubmit();
      }
      return;
    }

    // Remove a whole chip with one Backspace/Delete, exactly like a single character.
    if ((e.key === 'Backspace' || e.key === 'Delete') && !e.ctrlKey && !e.altKey && !e.metaKey) {
      const chip = adjacentChip(e.key === 'Backspace');
      if (chip) {
        e.preventDefault();
        deleteChip(chip);
      }
    }
  };

  const handleBeforeInput = (e: InputEvent): void => {
    // Keep the prompt plain text: no bold/italic/etc. from keyboard shortcuts.
    if (e.inputType.startsWith('format')) e.preventDefault();
  };

  // Insert plain text line by line so multi-line pastes produce the same paragraph blocks as Shift+Enter.
  const insertPlainText = (plain: string): void => {
    plain
      .replace(/\r\n?/g, '\n')
      .split('\n')
      .forEach((line, i) => {
        if (i > 0) document.execCommand('insertParagraph');
        if (line) document.execCommand('insertText', false, line);
      });
    sync();
  };

  const isAttachableDataFile = (file: File): boolean =>
    file.type.startsWith('image/') ||
    /\.(png|jpe?g|gif|webp|svg|bmp|csv|tsv|xlsx)$/i.test(file.name);

  const extractImageFiles = (list: DataTransfer | null): File[] => {
    if (!list) return [];
    const files: File[] = [];
    for (const item of Array.from(list.items ?? [])) {
      if (item.kind === 'file') {
        const f = item.getAsFile();
        if (f && isAttachableDataFile(f)) files.push(f);
      }
    }
    if (files.length === 0 && list.files?.length) {
      for (const f of Array.from(list.files)) {
        if (isAttachableDataFile(f)) {
          files.push(f);
        }
      }
    }
    return files;
  };

  const handlePaste = (e: ClipboardEvent): void => {
    const images = extractImageFiles(e.clipboardData);
    if (images.length > 0 && onAttachImages) {
      e.preventDefault();
      onAttachImages(images);
      return;
    }
    e.preventDefault();
    const plain = e.clipboardData?.getData('text/plain') ?? '';
    if (plain) insertPlainText(plain);
  };

  const handleDrop = (e: DragEvent): void => {
    const images = extractImageFiles(e.dataTransfer);
    if (images.length > 0 && onAttachImages) {
      e.preventDefault();
      e.stopPropagation();
      onAttachImages(images);
      return;
    }
    e.preventDefault();
    const plain = e.dataTransfer?.getData('text/plain') ?? '';
    const pos = document.caretRangeFromPoint?.(e.clientX, e.clientY);
    if (!plain || !pos) return;
    const sel = window.getSelection();
    sel?.removeAllRanges();
    sel?.addRange(pos);
    insertPlainText(plain);
  };

  const handleInput = (): void => {
    sync();
    evaluateMention();
  };

  const handleEditorClick = (e: MouseEvent): void => {
    const target = e.target;
    if (!(target instanceof Element)) return;
    const chip = target.closest<HTMLElement>(`.${CHIP_CLASS}`);
    if (!chip || !editorEl.contains(chip)) return;
    const id = chip.dataset.ticketId;
    if (!id) return;
    const ticket = tickets.find((t) => t.id === id);
    if (!ticket) return;
    e.preventDefault();
    onInspectTicket?.(ticket);
  };

  onMount(() => {
    const onSelectionChange = (): void => {
      if (document.activeElement === editorEl) evaluateMention();
      else if (mention) mention = null;
    };
    document.addEventListener('selectionchange', onSelectionChange);
    return () => document.removeEventListener('selectionchange', onSelectionChange);
  });

  // Keep chip status dots and titles live as tickets are edited or moved between columns.
  $effect(() => {
    const list = tickets;
    let changed = false;
    for (const chip of chips()) {
      if (paintChip(chip, list.find((t) => t.id === chip.dataset.ticketId))) {
        changed = true;
      }
    }
    if (changed) sync();
  });

  $effect(() => {
    if (disabled) mention = null;
  });

  /** Focus the editor with the caret at the end, where Kanban references are appended. */
  export const focus = (): void => {
    if (!editorEl || disabled) return;
    editorEl.focus();
    placeCaret(editorEl, editorEl.childNodes.length);
  };

  export const clear = (): void => {
    if (!editorEl) return;
    editorEl.replaceChildren();
    mention = null;
    dismissed = null;
    sync();
  };

  const appendLineWithToolChips = (container: HTMLElement, line: string): void => {
    const pattern = new RegExp(HASH_TOOL_PATTERN.source, 'gi');
    let last = 0;
    let match: RegExpExecArray | null;
    const tool = findHashToolById('computer-use');
    while ((match = pattern.exec(line)) !== null) {
      if (match.index > last) {
        container.append(document.createTextNode(line.slice(last, match.index)));
      }
      if (tool) {
        container.append(createToolChip(tool));
      } else {
        container.append(document.createTextNode(match[0]));
      }
      last = match.index + match[0].length;
    }
    if (last < line.length) {
      container.append(document.createTextNode(line.slice(last)));
    }
  };

  /** Replace the editor content with plain text (used when popping a queued message back to edit). */
  export const setText = (plain: string): void => {
    if (!editorEl) return;
    editorEl.replaceChildren();
    mention = null;
    dismissed = null;
    const lines = plain.replace(/\r\n?/g, '\n').split('\n');
    lines.forEach((line, i) => {
      if (i === 0) {
        if (line) appendLineWithToolChips(editorEl, line);
      } else {
        const div = document.createElement('div');
        if (line) appendLineWithToolChips(div, line);
        else div.append(document.createElement('br'));
        editorEl.append(div);
      }
    });
    sync();
    focus();
  };

  /** Append a ticket chip at the end of the prompt (used by the Kanban card's outgoing link). */
  export const appendTicket = (ticket: Ticket): void => {
    if (!editorEl || chips().some((c) => c.dataset.ticketId === ticket.id)) return;
    // Multi-line prompts keep their lines in blocks; append inside the last one so the chip stays on that line.
    const last = editorEl.lastElementChild;
    const line: HTMLElement =
      last && last === editorEl.lastChild && /^(DIV|P)$/.test(last.tagName) ? (last as HTMLElement) : editorEl;
    const placeholder = line.lastChild;
    if (placeholder instanceof HTMLBRElement) placeholder.remove();
    const current = serializePrompt(line);
    if (current && !/\s$/.test(current)) line.append(document.createTextNode(' '));
    const chip = createChip(ticket);
    paintChip(chip, ticket);
    line.append(chip, document.createTextNode(' '));
    sync();
  };
</script>

<div class="editor-wrap" class:menu-open={menuOpen} bind:this={wrapEl}>
  <div
    bind:this={editorEl}
    class="prompt-editor"
    class:compact
    style="--rows: {rows}"
    contenteditable={disabled ? 'false' : 'true'}
    role="textbox"
    tabindex="0"
    aria-multiline="true"
    aria-label={ariaLabel}
    aria-disabled={disabled}
    aria-autocomplete="list"
    aria-controls={menuOpen ? 'ticket-mention-menu' : undefined}
    aria-activedescendant={menuOpen && candidateCount ? `ticket-mention-${activeIndex}` : undefined}
    spellcheck="true"
    onkeydown={handleKeydown}
    onbeforeinput={handleBeforeInput}
    oninput={handleInput}
    onclick={handleEditorClick}
    onpaste={handlePaste}
    ondrop={handleDrop}
    onblur={() => (mention = null)}
  ></div>

  {#if menuOpen && mention}
    <div
      id="ticket-mention-menu"
      class="mention-menu"
      class:up={dropUp}
      style="left: {mention.left}px; top: {mention.top}px"
      role="listbox"
      aria-label={mention.kind === 'tool' ? 'Tools' : 'Tickets'}
    >
      {#if mention.kind === 'tool'}
        <span class="menu-heading">Tools</span>
        {#each toolCandidates as tool, i (tool.id)}
          <button
            id="ticket-mention-{i}"
            type="button"
            class="menu-item menu-item-tool"
            class:active={i === activeIndex}
            style="--st-color: {tool.accentColor}; --st-glow: {tool.accentGlow}"
            role="option"
            aria-selected={i === activeIndex}
            tabindex="-1"
            title="{tool.token} - {tool.description}"
            onmousedown={(e) => e.preventDefault()}
            onmousemove={() => (activeIndex = i)}
            onclick={() => selectToolCandidate(tool)}
          >
            <span class="item-dot" aria-hidden="true"></span>
            <span class="item-tool-copy">
              <span class="item-title">{tool.token}</span>
              <span class="item-desc">{tool.description}</span>
            </span>
          </button>
        {:else}
          <span class="menu-empty">No matching tools</span>
        {/each}
      {:else}
        <span class="menu-heading">{mention.query.trim() ? 'Tickets' : 'Recent tickets'}</span>
        {#each ticketCandidates as ticket, i (ticket.id)}
          {@const sm = statusMeta(ticket.status)}
          <button
            id="ticket-mention-{i}"
            type="button"
            class="menu-item"
            class:active={i === activeIndex}
            style="--st-color: {sm.color}; --st-glow: {sm.glow}"
            role="option"
            aria-selected={i === activeIndex}
            tabindex="-1"
            title="{ticket.title} - {sm.label}"
            onmousedown={(e) => e.preventDefault()}
            onmousemove={() => (activeIndex = i)}
            onclick={() => selectCandidate(ticket)}
          >
            <span class="item-dot" aria-hidden="true"></span>
            <span class="item-title">{ticket.title}</span>
            <span class="item-status">{sm.label}</span>
          </button>
        {:else}
          <span class="menu-empty">{tickets.length ? 'No matching open tickets' : 'No open tickets'}</span>
        {/each}
      {/if}
    </div>
  {/if}
</div>

<style>
  .editor-wrap {
    position: relative;
    z-index: 1;
  }

  /* Lift the whole editor so the menu floats over the agent selector, submit arrow, and selector pills. */
  .editor-wrap.menu-open {
    z-index: 30;
  }

  .prompt-editor {
    display: block;
    width: 100%;
    /* Scrollable text area stays strictly above .well-footer so long text never overlaps the model selector. */
    height: calc(var(--rows) * 1.6em + 22px);
    overflow-y: auto;
    padding: 16px 18px 6px 18px;
    font-size: 14.5px;
    line-height: 1.6;
    letter-spacing: -0.01em;
    color: #e4e4e7;
    caret-color: #e4e4e7;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    outline: none;
    cursor: text;
    transition: padding 260ms ease;
  }

  .prompt-editor.compact {
    height: calc(var(--rows) * 1.6em + 16px);
    padding: 12px 16px 4px 16px;
  }

  .prompt-editor[contenteditable='false'] {
    cursor: default;
  }

  /* Chips are created imperatively, so their styles must reach past Svelte's scoping. */
  .prompt-editor :global(.ticket-chip) {
    display: inline-block;
    max-width: min(320px, 100%);
    height: 20px;
    margin: 1.6px 0;
    padding: 0 8px 0 7px;
    vertical-align: top;
    border-radius: 6px;
    background: #1c1c20;
    border: 1px solid rgba(0, 0, 0, 0.6);
    box-shadow:
      0 1px 0 rgba(255, 255, 255, 0.07),
      inset 0 1px 0 rgba(255, 255, 255, 0.04);
    font-size: 12.5px;
    font-weight: 500;
    line-height: 18px;
    letter-spacing: -0.005em;
    color: #e4e4e7;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    cursor: pointer;
    transition: background-color 140ms ease, border-color 140ms ease, color 140ms ease;
  }

  .prompt-editor :global(.ticket-chip:hover:not(.missing)) {
    background: #24242a;
    border-color: rgba(255, 255, 255, 0.14);
    color: #fafafa;
  }

  .prompt-editor :global(.ticket-chip.missing) {
    cursor: default;
  }

  .prompt-editor :global(.ticket-chip .chip-dot) {
    display: inline-block;
    width: 6px;
    height: 6px;
    margin-right: 6px;
    vertical-align: 1px;
    border-radius: 50%;
    background: var(--st-color, #71717a);
    box-shadow: 0 0 5px var(--st-glow, transparent);
  }

  .prompt-editor :global(.ticket-chip.missing) {
    color: #71717a;
    text-decoration: line-through;
  }

  .prompt-editor :global(.ticket-chip.missing .chip-dot) {
    background: #3f3f46;
    box-shadow: none;
  }

  .prompt-editor :global(.tool-chip) {
    display: inline-block;
    max-width: min(260px, 100%);
    height: 20px;
    margin: 1.6px 0;
    padding: 0 8px 0 7px;
    vertical-align: top;
    border-radius: 6px;
    background: #1c1c20;
    border: 1px solid rgba(0, 0, 0, 0.6);
    box-shadow:
      0 1px 0 rgba(255, 255, 255, 0.07),
      inset 0 1px 0 rgba(255, 255, 255, 0.04);
    font-size: 12.5px;
    font-weight: 500;
    line-height: 18px;
    letter-spacing: -0.005em;
    color: #e4e4e7;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    cursor: default;
  }

  .prompt-editor :global(.tool-chip .tool-chip-dot) {
    display: inline-block;
    width: 6px;
    height: 6px;
    margin-right: 6px;
    vertical-align: 1px;
    border-radius: 50%;
    background: var(--tool-color, #60a5fa);
    box-shadow: 0 0 5px var(--tool-glow, rgba(96, 165, 250, 0.45));
  }

  .prompt-editor::-webkit-scrollbar {
    width: 6px;
  }

  .prompt-editor::-webkit-scrollbar-track {
    background: transparent;
  }

  .prompt-editor::-webkit-scrollbar-thumb {
    background: #27272a;
    border-radius: 3px;
  }

  .prompt-editor::-webkit-scrollbar-thumb:hover {
    background: #3f3f46;
  }

  .mention-menu {
    position: absolute;
    z-index: 40;
    width: 300px;
    padding: 6px;
    display: flex;
    flex-direction: column;
    gap: 1px;
    border-radius: 10px;
    background: #16161a;
    border: 1px solid rgba(255, 255, 255, 0.07);
    box-shadow: 0 12px 28px rgba(0, 0, 0, 0.65);
    animation: menu-in 140ms cubic-bezier(0.22, 1, 0.36, 1);
  }

  .mention-menu.up {
    transform: translateY(-100%);
    animation-name: menu-in-up;
  }

  @keyframes menu-in {
    from {
      opacity: 0;
      transform: translateY(-4px);
    }
    to {
      opacity: 1;
      transform: translateY(0);
    }
  }

  @keyframes menu-in-up {
    from {
      opacity: 0;
      transform: translateY(calc(-100% + 4px));
    }
    to {
      opacity: 1;
      transform: translateY(-100%);
    }
  }

  .menu-heading {
    padding: 4px 8px 6px;
    font-size: 10.5px;
    font-weight: 600;
    letter-spacing: 0.08em;
    text-transform: uppercase;
    color: #52525b;
    user-select: none;
  }

  .menu-item {
    display: flex;
    align-items: center;
    gap: 9px;
    width: 100%;
    padding: 7px 8px;
    border: none;
    border-radius: 6px;
    background: transparent;
    font-size: 13px;
    font-weight: 500;
    text-align: left;
    color: #a1a1aa;
    cursor: pointer;
    transition: background-color 120ms ease, color 120ms ease;
  }

  .menu-item.active {
    background: rgba(255, 255, 255, 0.05);
    color: #f4f4f5;
  }

  .item-dot {
    width: 6px;
    height: 6px;
    flex: 0 0 auto;
    border-radius: 50%;
    background: var(--st-color);
    box-shadow: 0 0 5px var(--st-glow);
  }

  .item-title {
    flex: 1 1 auto;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .item-status {
    flex: 0 0 auto;
    font-size: 11px;
    color: #52525b;
  }

  .menu-item-tool {
    align-items: flex-start;
    padding: 7px 8px;
  }

  .menu-item-tool .item-dot {
    margin-top: 5px;
  }

  .item-tool-copy {
    display: flex;
    flex-direction: column;
    gap: 1px;
    min-width: 0;
    flex: 1 1 auto;
  }

  .item-desc {
    font-size: 11px;
    font-weight: 400;
    color: #71717a;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .menu-empty {
    padding: 6px 8px 8px;
    font-size: 12.5px;
    color: #52525b;
    user-select: none;
  }
</style>
