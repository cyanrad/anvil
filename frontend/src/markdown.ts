import { Marked, type Tokens } from 'marked';
import hljs from 'highlight.js/lib/common';

const MAX_CACHE_ENTRIES = 500;
const MAX_HIGHLIGHT_CHARS = 20_000;

const LANG_ALIASES: Record<string, string> = {
  svelte: 'xml',
  vue: 'xml',
  html: 'xml',
  htm: 'xml',
  svg: 'xml',
  jsx: 'javascript',
  mjs: 'javascript',
  cjs: 'javascript',
  tsx: 'typescript',
  ts: 'typescript',
  js: 'javascript',
  sh: 'bash',
  zsh: 'bash',
  shell: 'bash',
  powershell: 'bash',
  ps1: 'bash',
  yml: 'yaml',
  md: 'markdown',
  py: 'python',
  rb: 'ruby',
  rs: 'rust',
  cs: 'csharp',
  cc: 'cpp',
  cxx: 'cpp',
  hpp: 'cpp',
  jsonc: 'json',
  toml: 'ini',
  patch: 'diff',
};

const escapeHtml = (s: string): string =>
  s
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');

const safeHref = (href: string | null | undefined): string => {
  if (!href) return '#';
  const trimmed = href.trim();
  if (/^(https?:|mailto:|file:|#|\/)/i.test(trimmed)) {
    return trimmed;
  }
  return '#';
};

const resolveHighlightLang = (rawLang: string): string | null => {
  if (!rawLang) return null;
  if (hljs.getLanguage(rawLang)) return rawLang;
  const aliased = LANG_ALIASES[rawLang];
  if (aliased && hljs.getLanguage(aliased)) return aliased;
  return null;
};

// Marked also emits a code token for an unfinished fence at the end of input.
const hasClosingFence = (raw: string): boolean => {
  const opening = /^ {0,3}(`{3,}|~{3,})/.exec(raw)?.[1];
  const closing = /\n {0,3}(`{3,}|~{3,})[ \t]*\n?$/.exec(raw)?.[1];
  return Boolean(opening && closing?.startsWith(opening));
};

// Further prose or code in the same part should not re-highlight earlier fences.
const liveBlocks = new Map<string, string>();
const highlightBlock = (text: string, language: string, streaming: boolean): string => {
  const key = `${language}\n${text}`;
  const cached = liveBlocks.get(key);
  if (cached !== undefined) return cached;
  const html = hljs.highlight(text, { language, ignoreIllegals: true }).value;
  if (streaming) {
    if (liveBlocks.size >= 16) liveBlocks.delete(liveBlocks.keys().next().value!);
    liveBlocks.set(key, html);
  }
  return html;
};

const createMarkdown = (streaming: boolean) => new Marked({
  gfm: true,
  breaks: true,
  renderer: {
    // Escape raw HTML so streamed model output can never inject arbitrary DOM into WebView2.
    html({ text }: Tokens.HTML | Tokens.Tag): string {
      return escapeHtml(text);
    },

    code({ text, lang, raw }: Tokens.Code): string {
      const cleanLang = (lang ?? '').trim().split(/\s+/)[0].toLowerCase();
      const resolvedLang = resolveHighlightLang(cleanLang);
      let highlighted: string;

      try {
        // Avoid highlightAuto() across ~37 grammars on unlabeled code/terminal blocks, which stalls long chats.
        if (resolvedLang && text.length <= MAX_HIGHLIGHT_CHARS && (!streaming || hasClosingFence(raw))) {
          highlighted = highlightBlock(text, resolvedLang, streaming);
        } else {
          highlighted = escapeHtml(text);
        }
      } catch {
        highlighted = escapeHtml(text);
      }

      const label = cleanLang ? escapeHtml(cleanLang.toUpperCase()) : 'CODE';
      const copyButton =
        `<button type="button" class="md-code-copy" aria-label="Copy code" title="Copy code">` +
        `<svg class="md-copy-icon" viewBox="0 0 16 16" fill="none" aria-hidden="true">` +
        `<rect x="5.5" y="5.5" width="8" height="8" rx="1.5" stroke="currentColor" stroke-width="1.35"/>` +
        `<path d="M10.5 5.5V3.5C10.5 2.95 10.05 2.5 9.5 2.5H3.5C2.95 2.5 2.5 2.95 2.5 3.5V9.5C2.5 10.05 2.95 10.5 3.5 10.5H5.5" stroke="currentColor" stroke-width="1.35" stroke-linecap="round"/>` +
        `</svg>` +
        `<svg class="md-check-icon" viewBox="0 0 16 16" fill="none" aria-hidden="true">` +
        `<path d="M3.5 8.5L6.5 11.5L12.5 4.75" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"/>` +
        `</svg>` +
        `</button>`;
      const header = `<div class="md-code-head"><span class="md-code-lang">${label}</span>${copyButton}</div>`;

      return `<div class="md-code-block">${header}<pre class="md-pre"><code class="hljs">${highlighted}</code></pre></div>`;
    },

    link({ href, title, tokens }: Tokens.Link): string {
      const label = this.parser.parseInline(tokens);
      const url = escapeHtml(safeHref(href));
      const titleAttr = title ? ` title="${escapeHtml(title)}"` : '';
      return `<a href="${url}"${titleAttr} target="_blank" rel="noopener noreferrer">${label}</a>`;
    },
  },
});

const md = createMarkdown(false);
const liveMarkdown = createMarkdown(true);
const renderCache = new Map<string, string>();

export const renderMarkdown = (source: string, streaming = false): string => {
  if (!source) return '';
  // Growing prefixes are short-lived. Never reuse their plain code for a final
  // render, including a stopped reply whose last fence was never closed.
  if (streaming) return liveMarkdown.parse(source, { async: false }) as string;
  const cached = renderCache.get(source);
  if (cached !== undefined) {
    // Refresh LRU recency.
    renderCache.delete(source);
    renderCache.set(source, cached);
    return cached;
  }

  const html = md.parse(source, { async: false }) as string;
  if (renderCache.size >= MAX_CACHE_ENTRIES) {
    const oldest = renderCache.keys().next().value;
    if (oldest !== undefined) renderCache.delete(oldest);
  }
  renderCache.set(source, html);
  return html;
};
