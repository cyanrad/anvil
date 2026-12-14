<script lang="ts">
  import type { FileDiff } from '../bindings/steel/internal/git/models.js';
  import { highlightHunkLines } from './codeHighlight.js';
  import { fileStatusMeta } from './gitMeta.js';

  let {
    diffs = [],
    emptyMessage = 'No diff to display.',
    collapsible = true,
  }: {
    diffs: FileDiff[];
    emptyMessage?: string;
    collapsible?: boolean;
  } = $props();

  let collapsed = $state<Record<string, boolean>>({});

  const highlightedHunksByFile = $derived(
    diffs.map((file) => {
      const path = file.path || file.oldPath || '';
      return (file.hunks ?? []).map((hunk) => highlightHunkLines(hunk.lines ?? [], path, file.oldPath || path));
    }),
  );

  const toggleFile = (path: string): void => {
    if (!collapsible) return;
    collapsed = { ...collapsed, [path]: !collapsed[path] };
  };
</script>

{#if diffs.length === 0}
  <div class="diff-empty">{emptyMessage}</div>
{:else}
  <div class="diff-list">
    {#each diffs as file, idx (`${file.path}-${idx}`)}
      {@const meta = fileStatusMeta(file.status)}
      {@const isCollapsed = Boolean(collapsed[file.path])}
      <section class="diff-file">
        <button
          type="button"
          class="diff-file-head"
          class:static={!collapsible}
          aria-expanded={!isCollapsed}
          onclick={() => toggleFile(file.path)}
        >
          <span class="head-left">
            {#if collapsible}
              <svg class="chev" class:open={!isCollapsed} viewBox="0 0 12 12" fill="none" aria-hidden="true">
                <path d="M4.25 2.5L7.75 6L4.25 9.5" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round" />
              </svg>
            {/if}
            <span class="status-char" style="color: {meta.color}" title={meta.label}>{meta.short}</span>
            <span class="file-path">
              {#if file.oldPath && file.oldPath !== file.path && file.status === 'R'}
                <span class="old-path">{file.oldPath}</span>
                <span class="arrow">→</span>
              {/if}
              {file.path}
            </span>
          </span>

          <span class="head-right">
            {#if file.additions > 0}
              <span class="stat-add">+{file.additions}</span>
            {/if}
            {#if file.deletions > 0}
              <span class="stat-del">-{file.deletions}</span>
            {/if}
          </span>
        </button>

        {#if !isCollapsed}
          {#if file.binary}
            <div class="diff-note">Binary file changed — inline diff unavailable.</div>
          {:else if (file.hunks?.length ?? 0) === 0}
            <div class="diff-note">No textual line changes in this file.</div>
          {:else}
            <div class="diff-body">
              <table class="diff-table">
                <tbody>
                  {#each file.hunks ?? [] as hunk, hIdx}
                    {@const htmlLines = highlightedHunksByFile[idx]?.[hIdx] ?? []}
                    <tr class="hunk-row">
                      <td class="ln ln-old"></td>
                      <td class="ln ln-new"></td>
                      <td class="sign"></td>
                      <td class="code hunk-code">{hunk.header}</td>
                    </tr>
                    {#each hunk.lines as line, lIdx}
                      <tr class="line-row kind-{line.kind}">
                        <td class="ln ln-old">{line.oldLine > 0 ? line.oldLine : ''}</td>
                        <td class="ln ln-new">{line.newLine > 0 ? line.newLine : ''}</td>
                        <td class="sign">
                          {line.kind === 'add' ? '+' : line.kind === 'del' ? '-' : ' '}
                        </td>
                        <td class="code"><pre class="hljs-code">{@html htmlLines[lIdx] ?? ''}</pre></td>
                      </tr>
                    {/each}
                  {/each}
                </tbody>
              </table>
              {#if file.truncated}
                <div class="diff-note">Diff output truncated for performance.</div>
              {/if}
            </div>
          {/if}
        {/if}
      </section>
    {/each}
  </div>
{/if}

<style>
  .diff-empty {
    padding: 36px 20px;
    text-align: center;
    font-size: 12px;
    color: #52525b;
    letter-spacing: 0.02em;
    text-shadow:
      0 -1px 0 rgba(0, 0, 0, 0.95),
      0 0.75px 0 rgba(255, 255, 255, 0.12);
    user-select: none;
  }

  .diff-list {
    display: flex;
    flex-direction: column;
    gap: 10px;
  }

  /* Recessed carved-metal diff container with no inner borders. */
  .diff-file {
    background: #141417;
    border: 1px solid #09090b;
    border-radius: 10px;
    overflow: hidden;
    box-shadow:
      inset 0 2px 5px rgba(0, 0, 0, 0.45),
      0 1px 0 rgba(255, 255, 255, 0.06);
  }

  .diff-file-head {
    width: 100%;
    padding: 8px 12px;
    border: none;
    background: #141417;
    color: #a1a1aa;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    cursor: pointer;
    text-align: left;
    transition: color 140ms ease;
  }

  .diff-file-head.static {
    cursor: default;
  }

  .diff-file-head:hover:not(.static) {
    color: #f4f4f5;
  }

  .diff-file-head:focus-visible {
    outline: none;
  }

  .head-left {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
  }

  .chev {
    width: 11px;
    height: 11px;
    flex: 0 0 auto;
    color: #52525b;
    transition: transform 140ms ease, color 140ms ease;
  }

  .diff-file-head:hover:not(.static) .chev {
    color: #a1a1aa;
  }

  .chev.open {
    transform: rotate(90deg);
  }

  .status-char {
    width: 12px;
    text-align: center;
    flex: 0 0 auto;
    font-size: 10.5px;
    font-weight: 700;
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
  }

  .file-path {
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    font-size: 12px;
    color: #d4d4d8;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    transition: color 140ms ease, text-shadow 140ms ease;
  }

  .diff-file-head:hover:not(.static) .file-path {
    color: #f4f4f5;
    text-shadow:
      0 0 3px rgba(228, 228, 231, 0.25),
      0 0 7px rgba(161, 161, 170, 0.12);
  }

  .old-path {
    color: #52525b;
  }

  .arrow {
    color: #3f3f46;
    margin: 0 5px;
  }

  .head-right {
    display: inline-flex;
    align-items: center;
    gap: 7px;
    flex: 0 0 auto;
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    font-size: 11px;
    font-variant-numeric: tabular-nums;
  }

  .stat-add {
    color: #4ade80;
  }

  .stat-del {
    color: #f87171;
  }

  .diff-note {
    padding: 12px 14px;
    font-size: 11.5px;
    color: #52525b;
    background: #101013;
  }

  .diff-body {
    overflow-x: auto;
    background: #101013;
    padding: 2px 0 4px;
  }

  .diff-body::-webkit-scrollbar {
    height: 6px;
  }

  .diff-body::-webkit-scrollbar-track {
    background: transparent;
  }

  .diff-body::-webkit-scrollbar-thumb {
    background: #27272a;
    border-radius: 3px;
  }

  .diff-table {
    width: 100%;
    border-collapse: collapse;
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    font-size: 12px;
    line-height: 1.55;
    font-variant-numeric: tabular-nums;
  }

  .hunk-row {
    background: rgba(255, 255, 255, 0.018);
  }

  .hunk-code {
    padding: 4px 10px 4px 4px;
    font-size: 10.5px;
    color: #52525b;
    white-space: pre;
    user-select: none;
  }

  .ln {
    width: 40px;
    min-width: 40px;
    padding: 0 8px 0 6px;
    text-align: right;
    color: #3f3f46;
    user-select: none;
    vertical-align: top;
  }

  .sign {
    width: 18px;
    min-width: 18px;
    text-align: center;
    user-select: none;
    color: #52525b;
    vertical-align: top;
  }

  .code {
    padding: 0 14px 0 4px;
    color: #c8c8d0;
    vertical-align: top;
  }

  .code pre {
    margin: 0;
    font: inherit;
    white-space: pre;
  }

  .line-row.kind-add {
    background: rgba(74, 222, 128, 0.08);
  }

  .line-row.kind-add .ln-old {
    box-shadow: inset 2px 0 0 rgba(74, 222, 128, 0.42);
  }

  .line-row.kind-add .ln {
    color: rgba(134, 239, 172, 0.48);
  }

  .line-row.kind-add .sign {
    color: #4ade80;
    font-weight: 600;
  }

  .line-row.kind-add .code {
    color: #e4e4e7;
  }

  .line-row.kind-del {
    background: rgba(248, 113, 113, 0.085);
  }

  .line-row.kind-del .ln-old {
    box-shadow: inset 2px 0 0 rgba(248, 113, 113, 0.45);
  }

  .line-row.kind-del .ln {
    color: rgba(252, 165, 165, 0.48);
  }

  .line-row.kind-del .sign {
    color: #f87171;
    font-weight: 600;
  }

  .line-row.kind-del .code {
    color: #e4e4e7;
  }

  .line-row.kind-add .code :global(.hljs-comment),
  .line-row.kind-del .code :global(.hljs-comment) {
    color: #7c7c89;
  }

  .code :global(mark.diff-word-add) {
    background: rgba(74, 222, 128, 0.22);
    color: inherit;
    border-radius: 2px;
    padding: 0 1px;
  }

  .code :global(mark.diff-word-del) {
    background: rgba(248, 113, 113, 0.24);
    color: inherit;
    border-radius: 2px;
    padding: 0 1px;
  }

  .line-row.kind-meta {
    color: #52525b;
  }
</style>
