<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import {
    Annotation,
    EditorSelection,
    EditorState,
    Prec,
    StateEffect,
    StateField,
    Transaction,
    type Extension,
    type Range,
  } from '@codemirror/state';
  import {
    Decoration,
    EditorView,
    WidgetType,
    drawSelection,
    keymap,
    type DecorationSet,
  } from '@codemirror/view';
  import { defaultKeymap, history, historyKeymap } from '@codemirror/commands';
  import { indentUnit } from '@codemirror/language';
  import { markdown } from '@codemirror/lang-markdown';
  import { autocompletion, type CompletionContext, type CompletionResult } from '@codemirror/autocomplete';
  import { SaveKnowledgeAsset } from '../bindings/cardivore/internal/store/store.js';
  import type { ProjectPage } from '../bindings/cardivore/internal/store/models.js';
  import {
    computeLineIndentChanges,
    indentLevelForLeading,
    LIST_INDENT,
    LIST_INDENT_WIDTH,
  } from './markdownIndent.js';
  import {
    applyMarkdownImageWidth,
    findInlineCodeRanges,
    findPageByWikiTarget,
    parseMarkdownImagesInLine,
    parseWikiLinksInLine,
    resolveKnowledgeAssetUrl,
  } from './wikiLinks.js';
  import type { TextMatch } from './textSearch.js';

  let {
    projectId,
    pageId,
    value,
    pages,
    onChange,
    onOpenWikiLink,
    onSaveShortcut,
  }: {
    projectId: string;
    pageId: string;
    value: string;
    pages: ProjectPage[];
    onChange: (nextValue: string) => void;
    onOpenWikiLink: (targetTitle: string) => void;
    onSaveShortcut?: () => void;
  } = $props();

  let hostEl: HTMLDivElement | undefined = $state();
  let view: EditorView | undefined;
  let draggingFiles = $state(false);
  let uploadingImage = $state(false);
  let toastMessage = $state('');
  let toastTimer: ReturnType<typeof setTimeout> | undefined;
  let lastSyncedPageId = '';
  let lastEmittedValue = '';
  let lastDecorationsSig = '';

  // Keep reactive snapshots accessible inside CodeMirror callbacks without recreating the view.
  let currentProjectId = '';
  let currentPages: ProjectPage[] = [];
  let currentOnChange: (v: string) => void = () => {};
  let currentOnOpenWikiLink: (t: string) => void = () => {};
  let currentOnSaveShortcut: (() => void) | undefined;

  const refreshDecorationsEffect = StateEffect.define<null>();
  const setSelectedImageEffect = StateEffect.define<string | null>();
  const setSearchHighlightEffect = StateEffect.define<{
    matches: readonly TextMatch[];
    activeIndex: number;
  }>();
  const externalSyncAnnotation = Annotation.define<boolean>();

  const searchMatchMark = Decoration.mark({ class: 'cm-find-match' });
  const searchActiveMark = Decoration.mark({ class: 'cm-find-match cm-find-match-active' });

  const searchHighlightField = StateField.define<DecorationSet>({
    create() {
      return Decoration.none;
    },
    update(prev, tr) {
      let next = tr.docChanged ? prev.map(tr.changes) : prev;
      for (const e of tr.effects) {
        if (e.is(setSearchHighlightEffect)) {
          const { matches, activeIndex } = e.value;
          const docLen = tr.state.doc.length;
          const ranges: Range<Decoration>[] = [];
          for (let i = 0; i < matches.length; i++) {
            const from = Math.max(0, Math.min(docLen, matches[i].from));
            const to = Math.max(from, Math.min(docLen, matches[i].to));
            if (to > from) {
              ranges.push((i === activeIndex ? searchActiveMark : searchMatchMark).range(from, to));
            }
          }
          next = Decoration.set(ranges, true);
        }
      }
      return next;
    },
    provide: (f) => EditorView.decorations.from(f),
  });

  const selectedImageField = StateField.define<string | null>({
    create() {
      return null;
    },
    update(prev, tr) {
      let next = prev;
      for (const e of tr.effects) {
        if (e.is(setSelectedImageEffect)) {
          next = e.value;
        }
      }
      if (next !== null && (tr.selection !== undefined || tr.docChanged)) {
        next = null;
      }
      return next;
    },
  });

  const showToast = (msg: string): void => {
    toastMessage = msg;
    if (toastTimer) clearTimeout(toastTimer);
    toastTimer = setTimeout(() => {
      toastMessage = '';
    }, 2200);
  };

  const copyImageToClipboard = async (url: string): Promise<boolean> => {
    try {
      const resp = await fetch(url);
      if (!resp.ok) return false;
      const rawBlob = await resp.blob();

      // Convert to PNG via canvas so Chromium / WebView2 ClipboardItem always accepts it.
      let pngBlob = rawBlob;
      if (rawBlob.type !== 'image/png') {
        const bitmap = await createImageBitmap(rawBlob);
        const canvas = document.createElement('canvas');
        canvas.width = bitmap.width;
        canvas.height = bitmap.height;
        const ctx = canvas.getContext('2d');
        if (!ctx) return false;
        ctx.drawImage(bitmap, 0, 0);
        bitmap.close();
        const converted = await new Promise<Blob | null>((resolve) =>
          canvas.toBlob((b) => resolve(b), 'image/png'),
        );
        if (!converted) return false;
        pngBlob = converted;
      }

      if (typeof ClipboardItem !== 'undefined' && navigator.clipboard?.write) {
        await navigator.clipboard.write([new ClipboardItem({ 'image/png': pngBlob })]);
        showToast('Image copied to clipboard');
        return true;
      }
      return false;
    } catch (err) {
      console.error('Copy image failed:', err);
      return false;
    }
  };

  class BulletWidget extends WidgetType {
    readonly level: number;

    constructor(level = 0) {
      super();
      this.level = level;
    }

    eq(other: BulletWidget): boolean {
      return this.level === other.level;
    }

    toDOM(): HTMLElement {
      const span = document.createElement('span');
      span.className = `cm-md-bullet-dot cm-md-bullet-lvl-${Math.min(this.level, 2)}`;
      span.textContent = this.level === 0 ? '•' : this.level === 1 ? '◦' : '▪';
      return span;
    }
    ignoreEvent(): boolean {
      return false;
    }
  }

  class HrWidget extends WidgetType {
    eq(): boolean {
      return true;
    }
    toDOM(): HTMLElement {
      const wrap = document.createElement('span');
      wrap.className = 'cm-md-hr';
      return wrap;
    }
    ignoreEvent(): boolean {
      return false;
    }
  }

  class CheckboxWidget extends WidgetType {
    readonly checked: boolean;
    readonly bracketPos: number;

    constructor(checked: boolean, bracketPos: number) {
      super();
      this.checked = checked;
      this.bracketPos = bracketPos;
    }

    eq(other: CheckboxWidget): boolean {
      return this.checked === other.checked && this.bracketPos === other.bracketPos;
    }

    toDOM(edView: EditorView): HTMLElement {
      const box = document.createElement('input');
      box.type = 'checkbox';
      box.className = 'cm-md-checkbox';
      box.checked = this.checked;
      box.setAttribute('aria-label', this.checked ? 'Mark incomplete' : 'Mark complete');
      box.addEventListener('mousedown', (e) => {
        e.preventDefault();
        e.stopPropagation();
        const nextChar = this.checked ? ' ' : 'x';
        edView.dispatch({
          changes: { from: this.bracketPos + 1, to: this.bracketPos + 2, insert: nextChar },
        });
      });
      return box;
    }

    ignoreEvent(): boolean {
      return true;
    }
  }

  class WikiLinkWidget extends WidgetType {
    readonly target: string;
    readonly display: string;
    readonly exists: boolean;

    constructor(target: string, display: string, exists: boolean) {
      super();
      this.target = target;
      this.display = display;
      this.exists = exists;
    }

    eq(other: WikiLinkWidget): boolean {
      return (
        this.target === other.target &&
        this.display === other.display &&
        this.exists === other.exists
      );
    }

    toDOM(): HTMLElement {
      const btn = document.createElement('span');
      btn.className = this.exists ? 'cm-md-wikilink' : 'cm-md-wikilink cm-md-wikilink-missing';
      btn.textContent = this.display;
      btn.title = this.exists
        ? `Open page: ${this.target}`
        : `Create & open page: ${this.target}`;
      btn.addEventListener('mousedown', (e) => {
        if (e.button !== 0) return;
        e.preventDefault();
        e.stopPropagation();
        currentOnOpenWikiLink(this.target);
      });
      return btn;
    }

    ignoreEvent(): boolean {
      return true;
    }
  }

  const COPY_ICON_SVG = `<svg viewBox="0 0 16 16" width="14" height="14" fill="none" aria-hidden="true"><rect x="5.5" y="5.5" width="7.5" height="7.5" rx="1.6" stroke="currentColor" stroke-width="1.35"/><path d="M10.5 5.5V4.1A1.6 1.6 0 0 0 8.9 2.5H4.1A1.6 1.6 0 0 0 2.5 4.1V8.9A1.6 1.6 0 0 0 4.1 10.5H5.5" stroke="currentColor" stroke-width="1.35" stroke-linecap="round"/></svg>`;
  const CHECK_ICON_SVG = `<svg viewBox="0 0 16 16" width="14" height="14" fill="none" aria-hidden="true"><path d="M3.5 8.5L6.5 11.5L12.5 4.75" stroke="#4ade80" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"/></svg>`;
  const MIN_IMAGE_WIDTH = 80;

  class ImageWidget extends WidgetType {
    readonly alt: string;
    readonly src: string;
    readonly url: string;
    readonly width: number | undefined;
    readonly selected: boolean;
    readonly compact: boolean;
    readonly centered: boolean;
    readonly imageIndex: number;

    constructor(
      alt: string,
      src: string,
      url: string,
      width: number | undefined,
      selected: boolean,
      compact: boolean,
      centered: boolean,
      imageIndex: number,
    ) {
      super();
      this.alt = alt;
      this.src = src;
      this.url = url;
      this.width = width;
      this.selected = selected;
      this.compact = compact;
      this.centered = centered;
      this.imageIndex = imageIndex;
    }

    eq(other: ImageWidget): boolean {
      return (
        this.alt === other.alt &&
        this.src === other.src &&
        this.url === other.url &&
        this.width === other.width &&
        this.selected === other.selected &&
        this.compact === other.compact &&
        this.centered === other.centered &&
        this.imageIndex === other.imageIndex
      );
    }

    private commitWidth(edView: EditorView, wrap: HTMLElement, nextWidth: number | null): void {
      try {
        const domPos = edView.posAtDOM(wrap);
        const line = edView.state.doc.lineAt(domPos);
        const imgs = parseMarkdownImagesInLine(line.text);
        const target = imgs[this.imageIndex] ?? imgs.find((i) => i.src === this.src);
        if (!target) return;
        const updated = applyMarkdownImageWidth(target.raw, nextWidth);
        if (updated === target.raw) return;
        edView.dispatch({
          changes: {
            from: line.from + target.from,
            to: line.from + target.to,
            insert: updated,
          },
        });
      } catch (err) {
        console.error('Commit image width failed:', err);
      }
    }

    toDOM(edView: EditorView): HTMLElement {
      const wrap = document.createElement('span');
      wrap.className = 'cm-md-image-wrap';
      if (this.centered) wrap.classList.add('centered');
      if (this.selected) wrap.classList.add('selected');
      if (this.compact) wrap.classList.add('preview-below');

      const frame = document.createElement('span');
      frame.className = 'cm-md-image-frame';

      const img = document.createElement('img');
      img.src = this.url;
      img.alt = this.alt || 'Image';
      img.className = this.width ? 'cm-md-image resized' : 'cm-md-image';
      if (this.width) {
        img.style.width = `${this.width}px`;
      }
      img.draggable = false;

      const copyBtn = document.createElement('button');
      copyBtn.type = 'button';
      copyBtn.className = 'cm-md-image-copy';
      copyBtn.setAttribute('aria-label', 'Copy image to clipboard');
      copyBtn.title = 'Copy image (Ctrl+C)';
      copyBtn.innerHTML = COPY_ICON_SVG;
      copyBtn.addEventListener('mousedown', (e) => {
        e.preventDefault();
        e.stopPropagation();
        void copyImageToClipboard(this.url).then((ok) => {
          if (!ok) return;
          copyBtn.innerHTML = CHECK_ICON_SVG;
          setTimeout(() => {
            if (copyBtn.isConnected) copyBtn.innerHTML = COPY_ICON_SVG;
          }, 1400);
        });
      });

      const sizeBadge = document.createElement('span');
      sizeBadge.className = 'cm-md-image-size-badge';
      sizeBadge.setAttribute('aria-hidden', 'true');

      const makeResizeHandle = (side: 'left' | 'right'): HTMLSpanElement => {
        const handle = document.createElement('span');
        handle.className = `cm-md-image-resize ${side}`;
        handle.title = 'Drag to resize · Double-click to reset';

        handle.addEventListener('dblclick', (e) => {
          e.preventDefault();
          e.stopPropagation();
          this.commitWidth(edView, wrap, null);
          showToast('Image size reset');
        });

        handle.addEventListener('mousedown', (e) => {
          if (e.button !== 0) return;
          e.preventDefault();
          e.stopPropagation();

          const startX = e.clientX;
          const startWidth = Math.round(img.getBoundingClientRect().width) || this.width || 320;
          const contentWidth =
            Math.round(edView.contentDOM.getBoundingClientRect().width - 12) || 780;
          const maxWidth = Math.max(MIN_IMAGE_WIDTH, Math.min(1200, contentWidth));
          // Centered images grow symmetrically around center, so 2x delta keeps the handle 1:1 under the cursor.
          const deltaScale = this.centered ? 2 : 1;
          let currentWidth = startWidth;
          let moved = false;

          frame.classList.add('resizing');
          img.classList.add('resized');
          sizeBadge.textContent = `${currentWidth} px`;

          const onMove = (ev: MouseEvent): void => {
            const rawDx = ev.clientX - startX;
            if (Math.abs(rawDx) > 2) moved = true;
            const signedDx = side === 'right' ? rawDx : -rawDx;
            currentWidth = Math.max(
              MIN_IMAGE_WIDTH,
              Math.min(maxWidth, Math.round(startWidth + signedDx * deltaScale)),
            );
            img.style.width = `${currentWidth}px`;
            sizeBadge.textContent = `${currentWidth} px`;
          };

          const onUp = (): void => {
            window.removeEventListener('mousemove', onMove);
            window.removeEventListener('mouseup', onUp);
            frame.classList.remove('resizing');
            if (moved && currentWidth !== startWidth) {
              this.commitWidth(edView, wrap, currentWidth);
            }
          };

          window.addEventListener('mousemove', onMove);
          window.addEventListener('mouseup', onUp);
        });

        return handle;
      };

      frame.appendChild(img);
      frame.appendChild(copyBtn);
      frame.appendChild(makeResizeHandle('left'));
      frame.appendChild(makeResizeHandle('right'));
      frame.appendChild(sizeBadge);
      wrap.appendChild(frame);

      if (this.alt && !this.alt.startsWith('image')) {
        const cap = document.createElement('span');
        cap.className = 'cm-md-image-caption';
        cap.textContent = this.alt;
        wrap.appendChild(cap);
      }

      wrap.addEventListener('mousedown', (e) => {
        if ((e.target as HTMLElement)?.closest('.cm-md-image-copy, .cm-md-image-resize')) return;
        // Double-click puts cursor on the line to edit raw markdown; single-click selects image for Ctrl+C.
        if (e.detail >= 2) {
          edView.dispatch({ effects: setSelectedImageEffect.of(null) });
          return;
        }
        edView.dispatch({ effects: setSelectedImageEffect.of(this.url) });
      });

      return wrap;
    }

    ignoreEvent(e: Event): boolean {
      const target = e.target as HTMLElement | null;
      if (target?.closest('.cm-md-image-copy, .cm-md-image-resize')) {
        return true;
      }
      return e.type === 'mousedown' && (e as MouseEvent).detail < 2;
    }
  }

  interface SpanRange {
    from: number;
    to: number;
  }

  const overlapsRanges = (from: number, to: number, spans: SpanRange[]): boolean =>
    spans.some((s) => from < s.to && to > s.from);

  /**
   * Builds all Obsidian Live Preview decorations for the document.
   * - Every line receives its semantic typography (headings stay large, bold stays bold, etc.).
   * - Active lines (intersecting any cursor/selection) reveal raw markdown syntax in muted color.
   * - Inactive lines hide markdown syntax characters and render clickable [[links]], checkboxes, and images.
   */
  const buildLivePreviewDecorations = (state: EditorState): DecorationSet => {
    const decos: Range<Decoration>[] = [];
    const doc = state.doc;

    const activeLines = new Set<number>();
    for (const r of state.selection.ranges) {
      const startLine = doc.lineAt(r.from).number;
      const endLine = doc.lineAt(r.to).number;
      for (let ln = startLine; ln <= endLine; ln++) {
        activeLines.add(ln);
      }
    }

    let inFence = false;

    for (let ln = 1; ln <= doc.lines; ln++) {
      const line = doc.line(ln);
      const text = line.text;
      const isActive = activeLines.has(ln);

      // Fenced code blocks: ```lang
      const fenceMatch = text.match(/^\s*(`{3,}|~{3,})(.*)$/);
      if (fenceMatch) {
        inFence = !inFence;
        decos.push(Decoration.line({ class: 'cm-md-fence-line' }).range(line.from));
        if (isActive) {
          decos.push(Decoration.mark({ class: 'cm-md-syntax' }).range(line.from, line.to));
        } else {
          decos.push(Decoration.mark({ class: 'cm-md-fence-muted' }).range(line.from, line.to));
        }
        continue;
      }

      if (inFence) {
        decos.push(Decoration.line({ class: 'cm-md-codeblock-line' }).range(line.from));
        continue;
      }

      // Horizontal rules: --- / *** / ___
      if (/^\s*(?:-\s*){3,}$|^\s*(?:\*\s*){3,}$|^\s*(?:_\s*){3,}$/.test(text)) {
        if (isActive) {
          decos.push(Decoration.mark({ class: 'cm-md-syntax' }).range(line.from, line.to));
        } else {
          decos.push(
            Decoration.replace({ widget: new HrWidget() }).range(line.from, line.to),
          );
        }
        continue;
      }

      const occupied: SpanRange[] = [];

      // Headings: # .. ######
      const headingMatch = text.match(/^(#{1,6})(\s+)/);
      if (headingMatch) {
        const level = headingMatch[1].length;
        const prefixLen = headingMatch[0].length;
        decos.push(Decoration.line({ class: `cm-md-h cm-md-h${level}` }).range(line.from));
        if (isActive) {
          decos.push(
            Decoration.mark({ class: 'cm-md-syntax cm-md-heading-hash' }).range(
              line.from,
              line.from + prefixLen,
            ),
          );
        } else {
          decos.push(Decoration.replace({}).range(line.from, line.from + prefixLen));
        }
        occupied.push({ from: 0, to: prefixLen });
      }

      // Blockquote: > ...
      const quoteMatch = !headingMatch ? text.match(/^(\s*>\s?)/) : null;
      if (quoteMatch) {
        const prefixLen = quoteMatch[1].length;
        decos.push(Decoration.line({ class: 'cm-md-quote' }).range(line.from));
        if (isActive) {
          decos.push(
            Decoration.mark({ class: 'cm-md-syntax' }).range(line.from, line.from + prefixLen),
          );
        } else {
          decos.push(Decoration.replace({}).range(line.from, line.from + prefixLen));
        }
        occupied.push({ from: 0, to: prefixLen });
      }

      // Task list item: - [ ] or - [x]
      const taskMatch = !headingMatch && !quoteMatch ? text.match(/^(\s*)([-*+]\s+)(\[[ xX]\])(\s+)/) : null;
      if (taskMatch) {
        const leading = taskMatch[1];
        const indentLen = leading.length;
        const level = indentLevelForLeading(leading);
        const bulletLen = taskMatch[2].length;
        const checkStr = taskMatch[3];
        const checked = checkStr[1].toLowerCase() === 'x';
        const markerStart = indentLen;
        const markerEnd = indentLen + bulletLen + checkStr.length + taskMatch[4].length;
        const bracketDocPos = line.from + indentLen + bulletLen;

        if (checked) {
          decos.push(Decoration.line({ class: 'cm-md-task-done' }).range(line.from));
        }
        if (isActive) {
          if (indentLen > 0) {
            decos.push(
              Decoration.mark({ class: 'cm-md-indent' }).range(line.from, line.from + indentLen),
            );
          }
          decos.push(
            Decoration.mark({ class: 'cm-md-syntax' }).range(
              line.from + markerStart,
              line.from + markerEnd,
            ),
          );
        } else {
          if (level > 0) {
            decos.push(
              Decoration.line({
                class: 'cm-md-nested-list',
                attributes: { style: `--md-indent: ${level}` },
              }).range(line.from),
            );
            decos.push(Decoration.replace({}).range(line.from, line.from + indentLen));
          }
          decos.push(
            Decoration.replace({
              widget: new CheckboxWidget(checked, bracketDocPos),
            }).range(line.from + markerStart, line.from + markerEnd),
          );
        }
        occupied.push({ from: 0, to: markerEnd });
      } else if (!headingMatch && !quoteMatch) {
        // Unordered list bullet: - item / * item / + item
        const bulletMatch = text.match(/^(\s*)([-*+])(\s+)/);
        if (bulletMatch) {
          const leading = bulletMatch[1];
          const indentLen = leading.length;
          const level = indentLevelForLeading(leading);
          const markerEnd = indentLen + bulletMatch[2].length + bulletMatch[3].length;
          if (isActive) {
            if (indentLen > 0) {
              decos.push(
                Decoration.mark({ class: 'cm-md-indent' }).range(line.from, line.from + indentLen),
              );
            }
            decos.push(
              Decoration.mark({ class: 'cm-md-syntax' }).range(
                line.from + indentLen,
                line.from + markerEnd,
              ),
            );
          } else {
            if (level > 0) {
              decos.push(
                Decoration.line({
                  class: 'cm-md-nested-list',
                  attributes: { style: `--md-indent: ${level}` },
                }).range(line.from),
              );
              decos.push(Decoration.replace({}).range(line.from, line.from + indentLen));
            }
            decos.push(
              Decoration.replace({ widget: new BulletWidget(level) }).range(
                line.from + indentLen,
                line.from + markerEnd,
              ),
            );
          }
          occupied.push({ from: 0, to: markerEnd });
        } else {
          // Ordered list: 1. item
          const numMatch = text.match(/^(\s*)(\d+\.)(\s+)/);
          if (numMatch) {
            const leading = numMatch[1];
            const start = leading.length;
            const level = indentLevelForLeading(leading);
            const end = start + numMatch[2].length;
            if (isActive) {
              if (start > 0) {
                decos.push(
                  Decoration.mark({ class: 'cm-md-indent' }).range(line.from, line.from + start),
                );
              }
            } else if (level > 0) {
              decos.push(
                Decoration.line({
                  class: 'cm-md-nested-list',
                  attributes: { style: `--md-indent: ${level}` },
                }).range(line.from),
              );
              decos.push(Decoration.replace({}).range(line.from, line.from + start));
            }
            decos.push(
              Decoration.mark({ class: 'cm-md-list-num' }).range(
                line.from + start,
                line.from + end,
              ),
            );
            occupied.push({ from: 0, to: end });
          }
        }
      }

      // Inline `code` spans (must be processed first so we don't format markdown inside code)
      const codeSpans = findInlineCodeRanges(text);
      for (const [cFrom, cTo] of codeSpans) {
        if (overlapsRanges(cFrom, cTo, occupied)) continue;
        // Count opening backticks
        let ticks = 1;
        while (cFrom + ticks < cTo && text[cFrom + ticks] === '`') ticks++;
        if (cTo - cFrom <= ticks * 2) continue;
        if (isActive) {
          decos.push(
            Decoration.mark({ class: 'cm-md-syntax' }).range(line.from + cFrom, line.from + cFrom + ticks),
          );
          decos.push(
            Decoration.mark({ class: 'cm-md-inline-code' }).range(
              line.from + cFrom + ticks,
              line.from + cTo - ticks,
            ),
          );
          decos.push(
            Decoration.mark({ class: 'cm-md-syntax' }).range(line.from + cTo - ticks, line.from + cTo),
          );
        } else {
          decos.push(Decoration.replace({}).range(line.from + cFrom, line.from + cFrom + ticks));
          decos.push(
            Decoration.mark({ class: 'cm-md-inline-code' }).range(
              line.from + cFrom + ticks,
              line.from + cTo - ticks,
            ),
          );
          decos.push(Decoration.replace({}).range(line.from + cTo - ticks, line.from + cTo));
        }
        occupied.push({ from: cFrom, to: cTo });
      }

      // Markdown images: ![alt](src) / ![alt|width](src)
      const images = parseMarkdownImagesInLine(text);
      const selectedImg = state.field(selectedImageField, false) ?? null;
      for (let imgIdx = 0; imgIdx < images.length; imgIdx++) {
        const img = images[imgIdx];
        if (overlapsRanges(img.from, img.to, occupied)) continue;
        const resolvedUrl = resolveKnowledgeAssetUrl(currentProjectId, img.src);
        const isSelected = selectedImg === resolvedUrl;
        const isStandalone = images.length === 1 && text.trim() === img.raw;
        if (isActive) {
          decos.push(
            Decoration.mark({ class: 'cm-md-syntax' }).range(line.from + img.from, line.from + img.to),
          );
          decos.push(
            Decoration.widget({
              widget: new ImageWidget(
                img.alt,
                img.src,
                resolvedUrl,
                img.width,
                isSelected,
                true,
                true,
                imgIdx,
              ),
              side: 1,
            }).range(line.from + img.to),
          );
        } else {
          decos.push(
            Decoration.replace({
              widget: new ImageWidget(
                img.alt,
                img.src,
                resolvedUrl,
                img.width,
                isSelected,
                false,
                isStandalone,
                imgIdx,
              ),
            }).range(line.from + img.from, line.from + img.to),
          );
        }
        occupied.push({ from: img.from, to: img.to });
      }

      // Obsidian Wiki links: [[Target]] / [[Target|Alias]]
      const wikiLinks = parseWikiLinksInLine(text);
      for (const wl of wikiLinks) {
        if (overlapsRanges(wl.from, wl.to, occupied)) continue;
        const exists = !!findPageByWikiTarget(currentPages, wl.target);
        if (isActive) {
          decos.push(
            Decoration.mark({ class: 'cm-md-syntax' }).range(line.from + wl.from, line.from + wl.from + 2),
          );
          decos.push(
            Decoration.mark({
              class: exists ? 'cm-md-wikilink-active' : 'cm-md-wikilink-active cm-md-wikilink-missing',
            }).range(line.from + wl.from + 2, line.from + wl.to - 2),
          );
          decos.push(
            Decoration.mark({ class: 'cm-md-syntax' }).range(line.from + wl.to - 2, line.from + wl.to),
          );
        } else {
          decos.push(
            Decoration.replace({
              widget: new WikiLinkWidget(wl.target, wl.display, exists),
            }).range(line.from + wl.from, line.from + wl.to),
          );
        }
        occupied.push({ from: wl.from, to: wl.to });
      }

      // Standard markdown links: [label](url)
      const extLinkRe = /(?<!!)\[([^\]\n]+)\]\(([^)\n]+)\)/g;
      let extMatch: RegExpExecArray | null;
      while ((extMatch = extLinkRe.exec(text)) !== null) {
        const from = extMatch.index;
        const to = from + extMatch[0].length;
        if (overlapsRanges(from, to, occupied)) continue;
        const labelLen = extMatch[1].length;
        const labelStart = from + 1;
        const labelEnd = labelStart + labelLen;
        if (isActive) {
          decos.push(Decoration.mark({ class: 'cm-md-syntax' }).range(line.from + from, line.from + labelStart));
          decos.push(Decoration.mark({ class: 'cm-md-ext-link' }).range(line.from + labelStart, line.from + labelEnd));
          decos.push(Decoration.mark({ class: 'cm-md-syntax' }).range(line.from + labelEnd, line.from + to));
        } else {
          decos.push(Decoration.replace({}).range(line.from + from, line.from + labelStart));
          decos.push(Decoration.mark({ class: 'cm-md-ext-link' }).range(line.from + labelStart, line.from + labelEnd));
          decos.push(Decoration.replace({}).range(line.from + labelEnd, line.from + to));
        }
        occupied.push({ from, to });
      }

      // Inline emphasis: ***bold italic***, **bold**, __bold__, ~~strike~~, *italic*, _italic_
      const inlinePatterns: Array<{ re: RegExp; delimLen: number; cls: string }> = [
        { re: /\*\*\*(.+?)\*\*\*/g, delimLen: 3, cls: 'cm-md-bold cm-md-italic' },
        { re: /\*\*(.+?)\*\*/g, delimLen: 2, cls: 'cm-md-bold' },
        { re: /(?<!\w)__(.+?)__(?!\w)/g, delimLen: 2, cls: 'cm-md-bold' },
        { re: /~~(.+?)~~/g, delimLen: 2, cls: 'cm-md-strike' },
        { re: /(?<!\*)\*([^*\n]+?)\*(?!\*)/g, delimLen: 1, cls: 'cm-md-italic' },
        { re: /(?<!\w)_([^_\n]+?)_(?!\w)/g, delimLen: 1, cls: 'cm-md-italic' },
      ];

      for (const pat of inlinePatterns) {
        let m: RegExpExecArray | null;
        while ((m = pat.re.exec(text)) !== null) {
          const from = m.index;
          const to = from + m[0].length;
          if (overlapsRanges(from, to, occupied)) continue;
          const innerFrom = from + pat.delimLen;
          const innerTo = to - pat.delimLen;
          if (innerTo <= innerFrom) continue;

          if (isActive) {
            decos.push(Decoration.mark({ class: 'cm-md-syntax' }).range(line.from + from, line.from + innerFrom));
            decos.push(Decoration.mark({ class: pat.cls }).range(line.from + innerFrom, line.from + innerTo));
            decos.push(Decoration.mark({ class: 'cm-md-syntax' }).range(line.from + innerTo, line.from + to));
          } else {
            decos.push(Decoration.replace({}).range(line.from + from, line.from + innerFrom));
            decos.push(Decoration.mark({ class: pat.cls }).range(line.from + innerFrom, line.from + innerTo));
            decos.push(Decoration.replace({}).range(line.from + innerTo, line.from + to));
          }
          occupied.push({ from, to });
        }
      }
    }

    return Decoration.set(decos, true);
  };

  const livePreviewField = StateField.define<DecorationSet>({
    create(state) {
      return buildLivePreviewDecorations(state);
    },
    update(prev, tr) {
      const needsRefresh =
        tr.docChanged ||
        tr.selection !== undefined ||
        tr.effects.some((e) => e.is(refreshDecorationsEffect) || e.is(setSelectedImageEffect));
      if (!needsRefresh) return prev;
      return buildLivePreviewDecorations(tr.state);
    },
    provide: (f) => EditorView.decorations.from(f),
  });

  /** Autocomplete source triggered when typing `[[` to link another page in this project. */
  const wikiLinkCompletion = (ctx: CompletionContext): CompletionResult | null => {
    const match = ctx.matchBefore(/\[\[[^[\]\n]*$/);
    if (!match) return null;
    const query = match.text.slice(2).toLowerCase();
    const after = ctx.state.sliceDoc(ctx.pos, ctx.pos + 2);
    const hasClosing = after === ']]';

    const options = currentPages
      .filter(
        (p) =>
          p.title.toLowerCase().includes(query) || p.slug.toLowerCase().includes(query),
      )
      .map((p) => ({
        label: p.title,
        detail: p.isIndex ? 'index' : 'page',
        apply: hasClosing ? p.title : `${p.title}]]`,
      }));

    return {
      from: match.from + 2,
      options,
      validFor: /^[^[\]\n]*$/,
    };
  };

  const fileToBase64 = (file: File): Promise<string> =>
    new Promise((resolve, reject) => {
      const reader = new FileReader();
      reader.onload = () => resolve(typeof reader.result === 'string' ? reader.result : '');
      reader.onerror = () => reject(reader.error ?? new Error('Failed to read image'));
      reader.readAsDataURL(file);
    });

  const isImageFile = (file: File): boolean =>
    file.type.startsWith('image/') ||
    /\.(png|jpe?g|gif|webp|svg|bmp)$/i.test(file.name);

  const insertImageFiles = async (files: File[], insertPos?: number): Promise<void> => {
    if (!view || !currentProjectId) return;
    const images = files.filter(isImageFile);
    if (images.length === 0) return;

    uploadingImage = true;
    try {
      const snippets: string[] = [];
      for (const file of images) {
        const b64 = await fileToBase64(file);
        const relPath = await SaveKnowledgeAsset(
          currentProjectId,
          file.name || 'pasted-image.png',
          b64,
        );
        const cleanAlt = (file.name || 'image').replace(/\.[^.]+$/, '').replace(/[[\]()]/g, '');
        snippets.push(`![${cleanAlt || 'image'}](${relPath})`);
      }

      if (snippets.length > 0 && view) {
        const pos = insertPos ?? view.state.selection.main.from;
        const line = view.state.doc.lineAt(pos);
        const needsLeadingNewline = line.text.trim().length > 0 && pos === line.to;
        const insertion = `${needsLeadingNewline ? '\n' : ''}${snippets.join('\n')}\n`;
        view.dispatch({
          changes: { from: pos, to: pos, insert: insertion },
          selection: { anchor: pos + insertion.length },
        });
        view.focus();
      }
    } catch (err) {
      showToast(err instanceof Error ? err.message : 'Failed to save image');
    } finally {
      uploadingImage = false;
    }
  };

  const editorTheme = EditorView.theme({
    '&': {
      backgroundColor: 'transparent',
      color: '#e4e4e7',
      fontSize: '15px',
      fontFamily: 'inherit',
      height: '100%',
    },
    '&.cm-focused': {
      outline: 'none',
    },
    '.cm-scroller': {
      fontFamily: 'inherit',
      lineHeight: '1.7',
      overflow: 'auto',
      padding: '8px 0 96px',
    },
    '.cm-content': {
      padding: '0 4px',
      maxWidth: '820px',
    },
    '.cm-line': {
      padding: '2px 2px',
    },
    '.cm-cursor, .cm-dropCursor': {
      borderLeftColor: '#f4f4f5',
      borderLeftWidth: '2px',
    },
    '&.cm-focused .cm-selectionBackground, .cm-selectionBackground': {
      backgroundColor: 'rgba(192, 132, 252, 0.22)',
    },
    '.cm-placeholder': {
      color: '#52525b',
    },
    '.cm-tooltip.cm-tooltip-autocomplete': {
      backgroundColor: '#18181b',
      border: '1px solid rgba(255, 255, 255, 0.14)',
      borderRadius: '10px',
      boxShadow: '0 14px 36px rgba(0, 0, 0, 0.65)',
      overflow: 'hidden',
      padding: '4px',
    },
    '.cm-tooltip.cm-tooltip-autocomplete > ul > li': {
      padding: '6px 10px',
      borderRadius: '6px',
      color: '#d4d4d8',
      fontSize: '13px',
    },
    '.cm-tooltip.cm-tooltip-autocomplete > ul > li[aria-selected]': {
      backgroundColor: 'rgba(192, 132, 252, 0.18)',
      color: '#f4f4f5',
    },
    '.cm-completionDetail': {
      color: '#71717a',
      fontSize: '10.5px',
      marginLeft: '8px',
      textTransform: 'uppercase',
      letterSpacing: '0.08em',
    },
  });

  const runLineIndent = (edView: EditorView, direction: 'indent' | 'outdent'): boolean => {
    const { state } = edView;
    if (state.readOnly) return false;
    const changes = computeLineIndentChanges(
      (n) => state.doc.line(n),
      (pos) => state.doc.lineAt(pos),
      state.selection.ranges,
      direction,
    );
    if (changes.length === 0) return true;
    const changeSet = state.changes(changes);
    const nextSel = state.selection.map(changeSet, 1);
    edView.dispatch({
      changes: changeSet,
      selection: nextSel,
      userEvent: direction === 'indent' ? 'input.indent' : 'delete.dedent',
    });
    return true;
  };

  const createExtensions = (): Extension[] => [
    history(),
    drawSelection(),
    EditorView.lineWrapping,
    EditorState.tabSize.of(LIST_INDENT_WIDTH),
    indentUnit.of(LIST_INDENT),
    markdown(),
    selectedImageField,
    livePreviewField,
    searchHighlightField,
    autocompletion({
      override: [wikiLinkCompletion],
      activateOnTyping: true,
      icons: false,
    }),
    Prec.high(
      keymap.of([
        {
          key: 'Tab',
          run: (edView) => runLineIndent(edView, 'indent'),
          shift: (edView) => runLineIndent(edView, 'outdent'),
        },
      ]),
    ),
    keymap.of([
      {
        key: 'Mod-s',
        run: () => {
          currentOnSaveShortcut?.();
          return true;
        },
      },
      ...defaultKeymap,
      ...historyKeymap,
    ]),
    editorTheme,
    EditorView.updateListener.of((update) => {
      if (update.docChanged) {
        const isExternal =
          update.transactions.length > 0 &&
          update.transactions.every((tr) => tr.annotation(externalSyncAnnotation));
        const next = update.state.doc.toString();
        lastEmittedValue = next;
        if (!isExternal) {
          currentOnChange(next);
        }
      }
    }),
    EditorView.domEventHandlers({
      paste(event) {
        const cd = event.clipboardData;
        if (!cd) return false;
        const files: File[] = [];
        for (const item of Array.from(cd.items ?? [])) {
          if (item.kind === 'file' && item.type.startsWith('image/')) {
            const f = item.getAsFile();
            if (f) files.push(f);
          }
        }
        if (files.length === 0 && cd.files?.length) {
          for (const f of Array.from(cd.files)) {
            if (isImageFile(f)) files.push(f);
          }
        }
        if (files.length > 0) {
          event.preventDefault();
          void insertImageFiles(files);
          return true;
        }
        return false;
      },
      copy(event, edView) {
        // 1) If an image widget is actively selected, copy the actual PNG image to clipboard!
        const selectedImg = edView.state.field(selectedImageField, false) ?? null;
        if (selectedImg) {
          event.preventDefault();
          void copyImageToClipboard(selectedImg);
          return true;
        }
        // 2) If selection is empty or strictly covers a single markdown image token, copy that image!
        const sel = edView.state.selection.main;
        const line = edView.state.doc.lineAt(sel.from);
        const imgs = parseMarkdownImagesInLine(line.text);
        if (imgs.length === 1) {
          const img = imgs[0];
          const trimmedLine = line.text.trim();
          const token = line.text.slice(img.from, img.to);
          const selectedText = edView.state.sliceDoc(sel.from, sel.to).trim();
          if ((sel.empty && trimmedLine === token) || selectedText === token) {
            const url = resolveKnowledgeAssetUrl(currentProjectId, img.src);
            // Put markdown text in clipboard immediately as sync fallback, then write PNG image async.
            event.clipboardData?.setData('text/plain', token);
            event.preventDefault();
            void copyImageToClipboard(url);
            return true;
          }
        }
        return false;
      },
      mousedown(event, edView) {
        // Ctrl/Cmd+Click on an active-line [[wikilink]] opens it immediately too.
        if (event.ctrlKey || event.metaKey) {
          const pos = edView.posAtCoords({ x: event.clientX, y: event.clientY });
          if (pos !== null) {
            const line = edView.state.doc.lineAt(pos);
            const rel = pos - line.from;
            for (const wl of parseWikiLinksInLine(line.text)) {
              if (rel >= wl.from && rel <= wl.to) {
                event.preventDefault();
                currentOnOpenWikiLink(wl.target);
                return true;
              }
            }
          }
        }
        return false;
      },
      dragover(event) {
        const hasFiles = Array.from(event.dataTransfer?.types ?? []).includes('Files');
        if (hasFiles) {
          event.preventDefault();
          draggingFiles = true;
          return true;
        }
        return false;
      },
      dragleave() {
        draggingFiles = false;
        return false;
      },
      drop(event, edView) {
        draggingFiles = false;
        const files = Array.from(event.dataTransfer?.files ?? []).filter(isImageFile);
        if (files.length === 0) return false;
        event.preventDefault();
        const dropPos = edView.posAtCoords({ x: event.clientX, y: event.clientY }) ?? undefined;
        void insertImageFiles(files, dropPos);
        return true;
      },
    }),
  ];

  $effect(() => {
    currentOnChange = onChange;
    currentOnOpenWikiLink = onOpenWikiLink;
    currentOnSaveShortcut = onSaveShortcut;
  });

  // Only refresh CodeMirror decorations when the project or the set of page titles/slugs actually changes
  // (NOT on every 450ms content auto-save).
  $effect(() => {
    currentProjectId = projectId;
    currentPages = pages;
    const sig = `${projectId}::${pages.map((p) => `${p.id}:${p.slug}:${p.title}`).join('|')}`;
    if (sig !== lastDecorationsSig) {
      lastDecorationsSig = sig;
      if (view) {
        view.dispatch({ effects: refreshDecorationsEffect.of(null) });
      }
    }
  });

  // Sync external document changes (switching pages or agent MCP updates) into CodeMirror cleanly.
  $effect(() => {
    const incomingPageId = pageId;
    const incomingValue = value;
    if (!view) return;

    if (incomingPageId !== lastSyncedPageId) {
      lastSyncedPageId = incomingPageId;
      lastEmittedValue = incomingValue;
      view.setState(
        EditorState.create({
          doc: incomingValue,
          extensions: createExtensions(),
        }),
      );
      return;
    }

    if (incomingValue !== lastEmittedValue && incomingValue !== view.state.doc.toString()) {
      lastEmittedValue = incomingValue;
      const curPos = Math.min(view.state.selection.main.head, incomingValue.length);
      view.dispatch({
        changes: { from: 0, to: view.state.doc.length, insert: incomingValue },
        selection: { anchor: curPos },
        annotations: [externalSyncAnnotation.of(true), Transaction.addToHistory.of(false)],
      });
    }
  });

  onMount(() => {
    if (!hostEl) return;
    currentProjectId = projectId;
    currentPages = pages;
    currentOnChange = onChange;
    currentOnOpenWikiLink = onOpenWikiLink;
    currentOnSaveShortcut = onSaveShortcut;
    lastSyncedPageId = pageId;
    lastEmittedValue = value;
    lastDecorationsSig = `${projectId}::${pages.map((p) => `${p.id}:${p.slug}:${p.title}`).join('|')}`;

    view = new EditorView({
      state: EditorState.create({
        doc: value,
        extensions: createExtensions(),
      }),
      parent: hostEl,
    });
  });

  export const focus = (): void => {
    view?.focus();
  };

  export const getSelectedText = (): string => {
    if (!view) return '';
    const { from, to } = view.state.selection.main;
    if (to <= from) return '';
    return view.state.sliceDoc(from, to);
  };

  export const getCursorOffset = (): number => {
    if (!view) return 0;
    return view.state.selection.main.head;
  };

  export const setSearchHighlight = (matches: readonly TextMatch[], activeIndex: number): void => {
    if (!view) return;
    view.dispatch({
      effects: setSearchHighlightEffect.of({ matches, activeIndex }),
    });
  };

  export const revealRange = (from: number, to: number): void => {
    if (!view) return;
    const docLen = view.state.doc.length;
    const safeFrom = Math.max(0, Math.min(docLen, from));
    const safeTo = Math.max(safeFrom, Math.min(docLen, to));
    view.dispatch({
      selection: EditorSelection.range(safeFrom, safeTo),
      effects: EditorView.scrollIntoView(EditorSelection.range(safeFrom, safeTo), { y: 'center' }),
    });
  };

  onDestroy(() => {
    if (toastTimer) clearTimeout(toastTimer);
    view?.destroy();
    view = undefined;
  });
</script>

<div
  class="live-editor-shell"
  class:drop-highlight={draggingFiles}
  role="region"
  aria-label="Markdown live editor"
>
  <div class="editor-host" bind:this={hostEl}></div>

  {#if draggingFiles}
    <div class="drop-banner" aria-hidden="true">DROP IMAGE TO EMBED</div>
  {/if}

  {#if uploadingImage}
    <div class="status-pill">Saving image…</div>
  {:else if toastMessage}
    <div class="status-pill">{toastMessage}</div>
  {/if}
</div>

<style>
  .live-editor-shell {
    position: relative;
    flex: 1 1 auto;
    min-height: 0;
    display: flex;
    flex-direction: column;
    border-radius: 12px;
    transition: box-shadow 140ms ease;
  }

  .live-editor-shell.drop-highlight {
    box-shadow: inset 0 0 0 1.5px rgba(192, 132, 252, 0.75);
    background: rgba(192, 132, 252, 0.04);
  }

  .editor-host {
    flex: 1 1 auto;
    min-height: 0;
    display: flex;
    flex-direction: column;
  }

  .editor-host :global(.cm-editor) {
    flex: 1 1 auto;
    min-height: 0;
  }

  .editor-host :global(.cm-scroller::-webkit-scrollbar) {
    width: 6px;
    height: 6px;
  }

  .editor-host :global(.cm-scroller::-webkit-scrollbar-track) {
    background: transparent;
  }

  .editor-host :global(.cm-scroller::-webkit-scrollbar-thumb) {
    background: #27272a;
    border-radius: 3px;
  }

  /* Headings remain large & stylized even while cursor is on the row showing ## */
  .editor-host :global(.cm-md-h) {
    font-weight: 600;
    color: #fafafa;
    letter-spacing: -0.02em;
    line-height: 1.3;
  }

  .editor-host :global(.cm-md-h1) {
    font-size: 1.95em;
    padding-top: 14px;
    padding-bottom: 6px;
  }

  .editor-host :global(.cm-md-h2) {
    font-size: 1.52em;
    padding-top: 12px;
    padding-bottom: 4px;
    border-bottom: 1px solid rgba(255, 255, 255, 0.06);
  }

  .editor-host :global(.cm-md-h3) {
    font-size: 1.26em;
    padding-top: 10px;
    padding-bottom: 2px;
  }

  .editor-host :global(.cm-md-h4) {
    font-size: 1.12em;
    padding-top: 8px;
  }

  .editor-host :global(.cm-md-h5) {
    font-size: 1.03em;
    color: #d4d4d8;
  }

  .editor-host :global(.cm-md-h6) {
    font-size: 0.94em;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: #a1a1aa;
  }

  /* Revealed markdown syntax tokens on the active row */
  .editor-host :global(.cm-md-syntax) {
    color: #52525b;
    font-weight: 400;
  }

  .editor-host :global(.cm-md-heading-hash) {
    color: #71717a;
    font-weight: 400;
    letter-spacing: 0;
  }

  .editor-host :global(.cm-md-bold) {
    font-weight: 650;
    color: #fafafa;
  }

  .editor-host :global(.cm-md-italic) {
    font-style: italic;
  }

  .editor-host :global(.cm-md-strike) {
    text-decoration: line-through;
    color: #71717a;
  }

  .editor-host :global(.cm-md-inline-code) {
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    font-size: 0.88em;
    padding: 1px 6px;
    border-radius: 5px;
    background: rgba(255, 255, 255, 0.07);
    border: 1px solid rgba(255, 255, 255, 0.07);
    color: #f4f4f5;
  }

  .editor-host :global(.cm-md-quote) {
    border-left: 2.5px solid #c084fc;
    padding-left: 14px;
    color: #a1a1aa;
  }

  .editor-host :global(.cm-md-codeblock-line) {
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    font-size: 13px;
    background: #111114;
    padding-left: 14px;
    padding-right: 14px;
    color: #d4d4d8;
  }

  .editor-host :global(.cm-md-fence-line) {
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    font-size: 11.5px;
    background: #111114;
    padding-left: 14px;
    padding-right: 14px;
  }

  .editor-host :global(.cm-md-fence-muted) {
    color: #3f3f46;
  }

  .editor-host :global(.cm-md-bullet-dot) {
    display: inline-block;
    width: 1.25em;
    color: #71717a;
    text-align: center;
    user-select: none;
  }

  .editor-host :global(.cm-md-bullet-lvl-1) {
    color: #a1a1aa;
  }

  .editor-host :global(.cm-md-bullet-lvl-2) {
    font-size: 0.78em;
    color: #71717a;
  }

  .editor-host :global(.cm-line.cm-md-nested-list) {
    padding-left: calc(2px + var(--md-indent, 0) * 28px);
  }

  .editor-host :global(.cm-md-indent) {
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    letter-spacing: 0;
  }

  .editor-host :global(.cm-md-list-num) {
    color: #71717a;
    font-variant-numeric: tabular-nums;
  }

  .editor-host :global(.cm-md-checkbox) {
    margin: 0 8px 0 2px;
    vertical-align: middle;
    accent-color: #c084fc;
    cursor: pointer;
    width: 14px;
    height: 14px;
  }

  .editor-host :global(.cm-md-task-done) {
    color: #71717a;
    text-decoration: line-through;
  }

  .editor-host :global(.cm-md-hr) {
    display: inline-block;
    width: 100%;
    height: 1px;
    vertical-align: middle;
    background: rgba(255, 255, 255, 0.12);
  }

  /* Obsidian [[Wiki Links]] */
  .editor-host :global(.cm-md-wikilink) {
    color: #c084fc;
    background: rgba(192, 132, 252, 0.1);
    border-radius: 5px;
    padding: 0 5px 1px;
    cursor: pointer;
    text-decoration: none;
    transition: background 120ms ease, color 120ms ease;
  }

  .editor-host :global(.cm-md-wikilink:hover) {
    background: rgba(192, 132, 252, 0.22);
    color: #e9d5ff;
  }

  .editor-host :global(.cm-md-wikilink-active) {
    color: #c084fc;
  }

  .editor-host :global(.cm-md-wikilink-missing) {
    color: #a78bfa;
    background: rgba(167, 139, 250, 0.06);
    border-bottom: 1px dashed rgba(167, 139, 250, 0.5);
  }

  .editor-host :global(.cm-md-ext-link) {
    color: #60a5fa;
    text-decoration: underline;
    text-decoration-color: rgba(96, 165, 250, 0.45);
    text-underline-offset: 2px;
  }

  /* Rendered inline images with default centering, icon copy button, and drag-to-resize handles */
  .editor-host :global(.cm-md-image-wrap) {
    display: inline-flex;
    flex-direction: column;
    align-items: center;
    gap: 6px;
    margin: 10px 0;
    max-width: 100%;
    vertical-align: top;
  }

  .editor-host :global(.cm-md-image-wrap.centered) {
    display: flex;
    width: 100%;
    align-items: center;
  }

  .editor-host :global(.cm-md-image-wrap.preview-below) {
    margin-top: 8px;
  }

  .editor-host :global(.cm-md-image-frame) {
    position: relative;
    display: inline-flex;
    width: fit-content;
    max-width: 100%;
    line-height: 0;
    border-radius: 10px;
    overflow: hidden;
    border: 1px solid rgba(255, 255, 255, 0.08);
    background: transparent;
    transition: border-color 140ms ease, box-shadow 140ms ease;
  }

  .editor-host :global(.cm-md-image-wrap.selected .cm-md-image-frame),
  .editor-host :global(.cm-md-image-frame.resizing) {
    border-color: #c084fc;
    box-shadow: 0 0 0 2px rgba(192, 132, 252, 0.28);
  }

  .editor-host :global(.cm-md-image) {
    display: block;
    width: auto;
    height: auto;
    min-width: 0;
    max-width: min(680px, 100%);
    max-height: 480px;
    user-select: none;
  }

  .editor-host :global(.cm-md-image.resized) {
    max-width: 100%;
    max-height: none;
  }

  .editor-host :global(.cm-md-image-copy) {
    position: absolute;
    top: 8px;
    right: 8px;
    z-index: 2;
    width: 28px;
    height: 28px;
    padding: 0;
    border-radius: 7px;
    border: 1px solid rgba(255, 255, 255, 0.14);
    background: rgba(17, 17, 20, 0.78);
    backdrop-filter: blur(6px);
    color: #d4d4d8;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    cursor: pointer;
    opacity: 0;
    transition: opacity 140ms ease, border-color 140ms ease, color 140ms ease, background-color 140ms ease;
  }

  .editor-host :global(.cm-md-image-frame:hover .cm-md-image-copy),
  .editor-host :global(.cm-md-image-wrap.selected .cm-md-image-copy) {
    opacity: 1;
  }

  .editor-host :global(.cm-md-image-frame.resizing .cm-md-image-copy) {
    opacity: 0;
    pointer-events: none;
  }

  .editor-host :global(.cm-md-image-copy:hover) {
    border-color: rgba(192, 132, 252, 0.7);
    background: rgba(24, 24, 29, 0.92);
    color: #ffffff;
  }

  .editor-host :global(.cm-md-image-resize) {
    position: absolute;
    top: 0;
    bottom: 0;
    width: 16px;
    z-index: 1;
    display: flex;
    align-items: center;
    justify-content: center;
    cursor: ew-resize;
    opacity: 0;
    transition: opacity 140ms ease;
  }

  .editor-host :global(.cm-md-image-resize.left) {
    left: 0;
  }

  .editor-host :global(.cm-md-image-resize.right) {
    right: 0;
  }

  .editor-host :global(.cm-md-image-resize::after) {
    content: '';
    width: 4px;
    height: 36px;
    max-height: 45%;
    border-radius: 999px;
    background: rgba(244, 244, 245, 0.78);
    border: 1px solid rgba(9, 9, 11, 0.7);
    box-shadow: 0 2px 8px rgba(0, 0, 0, 0.55);
    transition: background-color 140ms ease, transform 140ms ease;
  }

  .editor-host :global(.cm-md-image-frame:hover .cm-md-image-resize),
  .editor-host :global(.cm-md-image-wrap.selected .cm-md-image-resize),
  .editor-host :global(.cm-md-image-frame.resizing .cm-md-image-resize) {
    opacity: 1;
  }

  .editor-host :global(.cm-md-image-resize:hover::after),
  .editor-host :global(.cm-md-image-frame.resizing .cm-md-image-resize::after) {
    background: #c084fc;
    transform: scaleY(1.12);
  }

  .editor-host :global(.cm-md-image-size-badge) {
    position: absolute;
    bottom: 8px;
    right: 8px;
    z-index: 2;
    padding: 3px 8px;
    border-radius: 6px;
    background: rgba(12, 12, 15, 0.86);
    border: 1px solid rgba(192, 132, 252, 0.45);
    color: #f4f4f5;
    font-size: 11px;
    font-weight: 500;
    line-height: 1.2;
    font-variant-numeric: tabular-nums;
    pointer-events: none;
    opacity: 0;
    transition: opacity 100ms ease;
  }

  .editor-host :global(.cm-md-image-frame.resizing .cm-md-image-size-badge) {
    opacity: 1;
  }

  .editor-host :global(.cm-md-image-caption) {
    font-size: 11.5px;
    color: #71717a;
    text-align: center;
  }

  .editor-host :global(.cm-find-match) {
    background: rgba(245, 158, 11, 0.24);
    border-radius: 3px;
    box-shadow: 0 0 0 1px rgba(245, 158, 11, 0.28);
  }

  .editor-host :global(.cm-find-match-active) {
    background: rgba(245, 158, 11, 0.58);
    color: #09090b;
    box-shadow: 0 0 0 1px rgba(251, 191, 36, 0.92);
  }

  .drop-banner {
    position: absolute;
    inset: 12px;
    pointer-events: none;
    display: flex;
    align-items: center;
    justify-content: center;
    border-radius: 10px;
    border: 1.5px dashed rgba(192, 132, 252, 0.7);
    background: rgba(17, 17, 20, 0.75);
    color: #e9d5ff;
    font-size: 12px;
    font-weight: 600;
    letter-spacing: 0.16em;
  }

  .status-pill {
    position: absolute;
    bottom: 14px;
    right: 16px;
    padding: 5px 12px;
    border-radius: 999px;
    background: #18181b;
    border: 1px solid rgba(192, 132, 252, 0.35);
    color: #e4e4e7;
    font-size: 11.5px;
    box-shadow: 0 8px 24px rgba(0, 0, 0, 0.5);
    pointer-events: none;
  }
</style>
