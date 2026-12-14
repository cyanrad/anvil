<script lang="ts">
  import { clearOnEscape } from './searchInput.js';
  import {
    cycleSort,
    inferNumericColumns,
    queryTableRows,
    serializeSheet,
    type SortSpec,
    type TabularFormat,
    type TabularSheet,
  } from './tabular.js';

  const PAGE_SIZE = 200;

  let {
    format,
    label = '',
    sheets,
    raw,
    embedded = false,
    maxHeight = '420px',
    initialMode = 'table',
  }: {
    format: TabularFormat;
    label?: string;
    sheets: TabularSheet[];
    raw?: string;
    embedded?: boolean;
    maxHeight?: string;
    initialMode?: 'table' | 'raw';
  } = $props();

  let activeSheetIdx = $state(0);
  let viewMode = $state<'table' | 'raw' | null>(null);
  let globalQuery = $state('');
  let colFiltersOpen = $state(false);
  let columnFilters = $state<Record<number, string>>({});
  let sortSpec = $state<SortSpec | null>(null);
  let wrapCells = $state(false);
  let page = $state(0);
  let copied = $state(false);
  let copyTimer: ReturnType<typeof setTimeout> | undefined;

  // Keep activeSheetIdx within bounds when sheets change.
  const safeSheetIdx = $derived(
    sheets.length > 0 ? Math.min(Math.max(0, activeSheetIdx), sheets.length - 1) : 0,
  );
  const currentSheet = $derived<TabularSheet>(
    sheets[safeSheetIdx] ?? {
      name: format.toUpperCase(),
      headers: [],
      rows: [],
      totalRows: 0,
      truncated: false,
    },
  );

  const canShowRaw = $derived(typeof raw === 'string' && raw.length > 0);
  const effectiveMode = $derived((viewMode ?? initialMode) === 'raw' && canShowRaw ? 'raw' : 'table');

  const activeColFilterCount = $derived(
    Object.values(columnFilters).filter((v) => v.trim() !== '').length,
  );
  const hasActiveFilters = $derived(
    globalQuery.trim() !== '' || activeColFilterCount > 0,
  );
  const hasAnyTransform = $derived(hasActiveFilters || sortSpec !== null);

  const numericCols = $derived(
    inferNumericColumns(currentSheet.rows, currentSheet.headers.length),
  );

  const processedRows = $derived(
    queryTableRows(currentSheet.rows, globalQuery, columnFilters, sortSpec),
  );

  const totalPages = $derived(Math.max(1, Math.ceil(processedRows.length / PAGE_SIZE)));
  const safePage = $derived(Math.min(page, totalPages - 1));
  const pageStart = $derived(safePage * PAGE_SIZE);
  const visibleRows = $derived(processedRows.slice(pageStart, pageStart + PAGE_SIZE));

  const switchSheet = (idx: number): void => {
    if (idx === safeSheetIdx) return;
    activeSheetIdx = idx;
    globalQuery = '';
    columnFilters = {};
    sortSpec = null;
    page = 0;
  };

  const handleSort = (colIdx: number): void => {
    sortSpec = cycleSort(sortSpec, colIdx);
    page = 0;
  };

  const handleColumnFilterInput = (colIdx: number, value: string): void => {
    columnFilters = { ...columnFilters, [colIdx]: value };
    page = 0;
  };

  const resetAll = (): void => {
    globalQuery = '';
    columnFilters = {};
    sortSpec = null;
    page = 0;
  };

  const copyData = async (): Promise<void> => {
    const delimiter: ',' | '\t' = format === 'csv' ? ',' : '\t';
    const text =
      effectiveMode === 'raw' && raw
        ? raw
        : serializeSheet(
            currentSheet.headers,
            processedRows.map((r) => r.cells),
            delimiter,
          );
    if (!text) return;
    let ok = false;
    try {
      if (navigator.clipboard?.writeText) {
        await navigator.clipboard.writeText(text);
        ok = true;
      }
    } catch {
      // Fall back to textarea copy for WebView2 edge cases.
    }
    if (!ok) {
      try {
        const ta = document.createElement('textarea');
        ta.value = text;
        ta.style.position = 'fixed';
        ta.style.opacity = '0';
        document.body.appendChild(ta);
        ta.select();
        ok = document.execCommand('copy');
        document.body.removeChild(ta);
      } catch {
        ok = false;
      }
    }
    if (!ok) return;
    if (copyTimer) clearTimeout(copyTimer);
    copied = true;
    copyTimer = setTimeout(() => {
      copied = false;
    }, 1600);
  };

  const displayLabel = $derived(label || currentSheet.name || format.toUpperCase());
  const showLabelText = $derived(
    displayLabel.trim().toUpperCase() !== format.toUpperCase(),
  );
  const rowStatsText = $derived.by(() => {
    const cols = currentSheet.headers.length;
    const total = currentSheet.rows.length;
    if (hasActiveFilters) {
      return `${processedRows.length} / ${total} × ${cols}`;
    }
    if (currentSheet.truncated && currentSheet.totalRows > total) {
      return `${total.toLocaleString()}+ / ${currentSheet.totalRows.toLocaleString()} × ${cols}`;
    }
    return `${total.toLocaleString()} × ${cols}`;
  });
</script>

<div class="dtv-card" class:embedded style="--dtv-max-h: {maxHeight}">
  {#if !embedded}
    <div class="dtv-head">
      <div class="dtv-head-left">
        <span class="dtv-fmt fmt-{format}">{format.toUpperCase()}</span>
        {#if showLabelText}
          <span class="dtv-label" title={displayLabel}>{displayLabel.toUpperCase()}</span>
        {/if}
        <span class="dtv-stats" class:filtered={hasActiveFilters}>[ {rowStatsText} ]</span>
      </div>

      <div class="dtv-head-right">
        {#if canShowRaw}
          <div class="dtv-mode-group" role="tablist" aria-label="View mode">
            <button
              type="button"
              role="tab"
              aria-selected={effectiveMode === 'table'}
              class="dtv-mode-btn"
              class:active={effectiveMode === 'table'}
              onclick={() => (viewMode = 'table')}
            >
              TABLE
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={effectiveMode === 'raw'}
              class="dtv-mode-btn"
              class:active={effectiveMode === 'raw'}
              onclick={() => (viewMode = 'raw')}
            >
              RAW
            </button>
          </div>
        {/if}

        {#if effectiveMode === 'table'}
          <button
            type="button"
            class="dtv-icon-btn"
            class:active={wrapCells}
            aria-pressed={wrapCells}
            aria-label={wrapCells ? 'Disable text wrap' : 'Wrap cell text'}
            title={wrapCells ? 'Single-line cells' : 'Wrap cell text'}
            onclick={() => (wrapCells = !wrapCells)}
          >
            <svg viewBox="0 0 16 16" fill="none" aria-hidden="true">
              <path
                d="M2.5 4h11M2.5 8h8.25a2.25 2.25 0 1 1 0 4.5H8.5m0 0 1.75-1.75M8.5 12.5l1.75 1.75M2.5 12h3"
                stroke="currentColor"
                stroke-width="1.3"
                stroke-linecap="round"
                stroke-linejoin="round"
              />
            </svg>
          </button>
        {/if}

        <button
          type="button"
          class="dtv-icon-btn"
          class:copied
          aria-label={copied ? 'Copied' : effectiveMode === 'raw' ? 'Copy raw text' : 'Copy table'}
          title={copied
            ? 'Copied'
            : effectiveMode === 'raw'
              ? 'Copy raw text'
              : hasAnyTransform
                ? `Copy visible rows (${format === 'csv' ? 'CSV' : 'TSV'})`
                : `Copy table (${format === 'csv' ? 'CSV' : 'TSV'})`}
          onclick={() => void copyData()}
        >
          {#if copied}
            <svg viewBox="0 0 16 16" fill="none" aria-hidden="true">
              <path
                d="M3.5 8.5L6.5 11.5L12.5 4.75"
                stroke="currentColor"
                stroke-width="1.6"
                stroke-linecap="round"
                stroke-linejoin="round"
              />
            </svg>
          {:else}
            <svg viewBox="0 0 16 16" fill="none" aria-hidden="true">
              <rect x="5.5" y="5.5" width="8" height="8" rx="1.5" stroke="currentColor" stroke-width="1.35" />
              <path
                d="M10.5 5.5V3.5C10.5 2.95 10.05 2.5 9.5 2.5H3.5C2.95 2.5 2.5 2.95 2.5 3.5V9.5C2.5 10.05 2.95 10.5 3.5 10.5H5.5"
                stroke="currentColor"
                stroke-width="1.35"
                stroke-linecap="round"
              />
            </svg>
          {/if}
        </button>
      </div>
    </div>
  {/if}

  {#if effectiveMode === 'raw'}
    <pre class="dtv-raw"><code>{raw}</code></pre>
  {:else}
    {#if sheets.length > 1}
      <div class="dtv-sheets" role="tablist" aria-label="Worksheets">
        {#each sheets as sh, idx (sh.name + ':' + idx)}
          <button
            type="button"
            role="tab"
            aria-selected={idx === safeSheetIdx}
            class="dtv-sheet-tab"
            class:active={idx === safeSheetIdx}
            onclick={() => switchSheet(idx)}
          >
            <span class="dtv-sheet-name">{sh.name}</span>
            <span class="dtv-sheet-count">{sh.rows.length}</span>
          </button>
        {/each}
      </div>
    {/if}

    <div class="dtv-toolbar">
      <div class="dtv-search-wrap">
        <svg class="dtv-search-ico" viewBox="0 0 16 16" fill="none" aria-hidden="true">
          <circle cx="7" cy="7" r="4.5" stroke="currentColor" stroke-width="1.35" />
          <path d="M10.5 10.5L13.5 13.5" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" />
        </svg>
        <input
          type="text"
          class="dtv-search-input"
          placeholder="Filter rows…"
          aria-label="Filter table rows"
          use:clearOnEscape
          bind:value={globalQuery}
          oninput={() => {
            page = 0;
          }}
        />
        {#if globalQuery}
          <button
            type="button"
            class="dtv-clear-x"
            aria-label="Clear filter"
            onclick={() => {
              globalQuery = '';
              page = 0;
            }}
          >
            ×
          </button>
        {/if}
      </div>

      <div class="dtv-toolbar-actions">
        {#if embedded}
          <span class="dtv-stats inline" class:filtered={hasActiveFilters}>[ {rowStatsText} ]</span>
          <button
            type="button"
            class="dtv-tool-btn"
            class:active={wrapCells}
            aria-pressed={wrapCells}
            title={wrapCells ? 'Single-line cells' : 'Wrap cell text'}
            onclick={() => (wrapCells = !wrapCells)}
          >
            WRAP
          </button>
        {/if}

        <button
          type="button"
          class="dtv-tool-btn"
          class:active={colFiltersOpen || activeColFilterCount > 0}
          aria-expanded={colFiltersOpen}
          title="Toggle per-column filters (supports text, >10, <50, =exact, !=val)"
          onclick={() => (colFiltersOpen = !colFiltersOpen)}
        >
          <svg viewBox="0 0 16 16" fill="none" aria-hidden="true">
            <path
              d="M2.5 3.5h11l-4.2 5v4l-2.6 1.2V8.5l-4.2-5Z"
              stroke="currentColor"
              stroke-width="1.25"
              stroke-linejoin="round"
            />
          </svg>
          <span>COLUMNS</span>
          {#if activeColFilterCount > 0}
            <span class="dtv-badge">{activeColFilterCount}</span>
          {/if}
        </button>

        {#if hasAnyTransform}
          <button type="button" class="dtv-tool-btn reset" onclick={resetAll}>
            RESET
          </button>
        {/if}

        {#if embedded}
          <button
            type="button"
            class="dtv-tool-btn"
            class:copied
            title={hasAnyTransform ? 'Copy visible rows' : 'Copy table'}
            onclick={() => void copyData()}
          >
            {copied ? 'COPIED ✓' : 'COPY'}
          </button>
        {/if}
      </div>
    </div>

    {#if currentSheet.headers.length === 0}
      <div class="dtv-empty">Empty sheet - no tabular data found.</div>
    {:else}
      <div class="dtv-scroll">
        <table class="dtv-table" class:wrap={wrapCells}>
          <thead>
            <tr class="dtv-head-row">
              <th class="dtv-th-num" scope="col" aria-label="Row number">#</th>
              {#each currentSheet.headers as header, colIdx (colIdx)}
                {@const isSorted = sortSpec?.colIndex === colIdx}
                {@const sortDir = isSorted ? sortSpec?.direction : undefined}
                <th
                  class="dtv-th"
                  class:numeric={numericCols[colIdx]}
                  class:sorted={isSorted}
                  scope="col"
                  aria-sort={sortDir === 'asc' ? 'ascending' : sortDir === 'desc' ? 'descending' : 'none'}
                >
                  <button
                    type="button"
                    class="dtv-th-btn"
                    title={`Sort by ${header}`}
                    onclick={() => handleSort(colIdx)}
                  >
                    <span class="dtv-th-text">{header}</span>
                    <span class="dtv-sort-ico" class:active={isSorted} aria-hidden="true">
                      {#if sortDir === 'asc'}
                        <svg viewBox="0 0 12 12" fill="none">
                          <path d="M3 7.5L6 4.25L9 7.5" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" />
                        </svg>
                      {:else if sortDir === 'desc'}
                        <svg viewBox="0 0 12 12" fill="none">
                          <path d="M3 4.5L6 7.75L9 4.5" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" />
                        </svg>
                      {:else}
                        <svg viewBox="0 0 12 12" fill="none">
                          <path d="M3.5 4.75L6 2.5L8.5 4.75M3.5 7.25L6 9.5L8.5 7.25" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" />
                        </svg>
                      {/if}
                    </span>
                  </button>
                </th>
              {/each}
            </tr>

            {#if colFiltersOpen}
              <tr class="dtv-filter-row">
                <th class="dtv-th-num filter-gutter" aria-hidden="true"></th>
                {#each currentSheet.headers as header, colIdx (colIdx)}
                  <th class="dtv-filter-cell">
                    <input
                      type="text"
                      class="dtv-col-input"
                      placeholder={numericCols[colIdx] ? 'Filter (>10, =0)…' : 'Filter…'}
                      aria-label={`Filter ${header}`}
                      use:clearOnEscape
                      value={columnFilters[colIdx] ?? ''}
                      oninput={(e) => handleColumnFilterInput(colIdx, e.currentTarget.value)}
                    />
                  </th>
                {/each}
              </tr>
            {/if}
          </thead>

          <tbody>
            {#if visibleRows.length === 0}
              <tr>
                <td class="dtv-no-match" colspan={currentSheet.headers.length + 1}>
                  <span>No matching rows</span>
                  {#if hasActiveFilters}
                    <button type="button" class="dtv-inline-reset" onclick={resetAll}>
                      Clear filters
                    </button>
                  {/if}
                </td>
              </tr>
            {:else}
              {#each visibleRows as row (row.originalIndex)}
                <tr class="dtv-row">
                  <td class="dtv-row-num">{row.originalIndex + 1}</td>
                  {#each currentSheet.headers as _, colIdx (colIdx)}
                    {@const val = row.cells[colIdx] ?? ''}
                    <td
                      class="dtv-cell"
                      class:numeric={numericCols[colIdx]}
                      class:empty={val === ''}
                      title={val.length > 28 ? val : undefined}
                    >
                      {val}
                    </td>
                  {/each}
                </tr>
              {/each}
            {/if}
          </tbody>
        </table>
      </div>

      {#if totalPages > 1 || currentSheet.truncated}
        <div class="dtv-footer">
          <span class="dtv-foot-info">
            Showing {(pageStart + 1).toLocaleString()}–{Math.min(pageStart + visibleRows.length, processedRows.length).toLocaleString()} of {processedRows.length.toLocaleString()} rows
            {#if currentSheet.truncated}
              <span class="dtv-trunc-note">
                (file preview capped at {currentSheet.rows.length.toLocaleString()} of {currentSheet.totalRows.toLocaleString()} rows)
              </span>
            {/if}
          </span>

          {#if totalPages > 1}
            <div class="dtv-pager">
              <button
                type="button"
                class="dtv-page-btn"
                disabled={safePage <= 0}
                onclick={() => (page = Math.max(0, safePage - 1))}
              >
                PREV
              </button>
              <span class="dtv-page-num">{safePage + 1} / {totalPages}</span>
              <button
                type="button"
                class="dtv-page-btn"
                disabled={safePage >= totalPages - 1}
                onclick={() => (page = Math.min(totalPages - 1, safePage + 1))}
              >
                NEXT
              </button>
            </div>
          {/if}
        </div>
      {/if}
    {/if}
  {/if}
</div>

<style>
  .dtv-card {
    margin: 10px 0;
    border-radius: 10px;
    background: #121215;
    border: 1px solid #09090b;
    box-shadow:
      inset 0 2px 5px rgba(0, 0, 0, 0.55),
      0 1px 0 rgba(255, 255, 255, 0.07);
    overflow: hidden;
    display: flex;
    flex-direction: column;
  }

  .dtv-card.embedded {
    margin: 0;
    border: none;
    border-radius: 0;
    box-shadow: none;
    background: #101013;
  }

  .dtv-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    padding: 5px 8px 5px 12px;
    border-bottom: 1px solid rgba(255, 255, 255, 0.06);
    background-image: radial-gradient(
      circle 0.65px at 50% 50%,
      rgba(255, 255, 255, 0.07) 100%,
      transparent 100%
    );
    background-size: 7px 7px;
    user-select: none;
    min-width: 0;
  }

  .dtv-head-left {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
    flex: 1 1 auto;
  }

  .dtv-fmt {
    flex: 0 0 auto;
    padding: 1px 5px;
    border-radius: 4px;
    font-size: 9px;
    font-weight: 600;
    letter-spacing: 0.12em;
    border: 1px solid rgba(255, 255, 255, 0.08);
    background: rgba(255, 255, 255, 0.04);
    color: #a1a1aa;
  }

  .dtv-fmt.fmt-tsv {
    color: #93c5fd;
    border-color: rgba(96, 165, 250, 0.25);
    background: rgba(96, 165, 250, 0.08);
  }

  .dtv-fmt.fmt-csv {
    color: #fcd34d;
    border-color: rgba(251, 191, 36, 0.25);
    background: rgba(251, 191, 36, 0.08);
  }

  .dtv-fmt.fmt-xlsx {
    color: #86efac;
    border-color: rgba(74, 222, 128, 0.25);
    background: rgba(74, 222, 128, 0.08);
  }

  .dtv-label {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 9.5px;
    font-weight: 500;
    letter-spacing: 0.13em;
    color: #8b8b96;
  }

  .dtv-stats {
    flex: 0 0 auto;
    font-size: 9.5px;
    font-weight: 500;
    letter-spacing: 0.08em;
    font-variant-numeric: tabular-nums;
    color: #52525b;
  }

  .dtv-stats.filtered {
    color: #93c5fd;
  }

  .dtv-stats.inline {
    margin-right: 4px;
  }

  .dtv-head-right {
    display: flex;
    align-items: center;
    gap: 6px;
    flex: 0 0 auto;
  }

  .dtv-mode-group {
    display: inline-flex;
    align-items: center;
    padding: 2px;
    border-radius: 6px;
    background: #0e0e11;
    border: 1px solid rgba(255, 255, 255, 0.06);
  }

  .dtv-mode-btn {
    height: 19px;
    padding: 0 7px;
    border: none;
    border-radius: 4px;
    background: transparent;
    color: #63636e;
    font: inherit;
    font-size: 9px;
    font-weight: 600;
    letter-spacing: 0.11em;
    cursor: pointer;
    transition: color 140ms ease, background-color 140ms ease, text-shadow 140ms ease;
  }

  .dtv-mode-btn:hover {
    color: #d4d4d8;
  }

  .dtv-mode-btn.active {
    background: #1f1f25;
    color: #f4f4f5;
    text-shadow: 0 0 6px rgba(244, 244, 245, 0.25);
  }

  .dtv-icon-btn {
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

  .dtv-icon-btn svg {
    width: 13px;
    height: 13px;
  }

  .dtv-icon-btn:hover,
  .dtv-icon-btn:focus-visible {
    outline: none;
    background: rgba(255, 255, 255, 0.06);
    border-color: rgba(255, 255, 255, 0.1);
    color: #e4e4e7;
  }

  .dtv-icon-btn.active {
    background: rgba(96, 165, 250, 0.12);
    border-color: rgba(96, 165, 250, 0.25);
    color: #93c5fd;
  }

  .dtv-icon-btn.copied {
    color: #86efac;
  }

  /* Multi-sheet tabs bar for XLSX workbooks */
  .dtv-sheets {
    display: flex;
    align-items: center;
    gap: 2px;
    padding: 5px 10px 0;
    background: #141417;
    border-bottom: 1px solid rgba(255, 255, 255, 0.06);
    overflow-x: auto;
    user-select: none;
  }

  .dtv-sheet-tab {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 5px 10px 6px;
    border: none;
    border-bottom: 2px solid transparent;
    background: transparent;
    color: #71717a;
    font: inherit;
    font-size: 11px;
    font-weight: 500;
    white-space: nowrap;
    cursor: pointer;
    transition: color 140ms ease, border-color 140ms ease, text-shadow 140ms ease;
  }

  .dtv-sheet-tab:hover {
    color: #d4d4d8;
  }

  .dtv-sheet-tab.active {
    color: #f4f4f5;
    border-bottom-color: #4ade80;
    text-shadow: 0 0 8px rgba(74, 222, 128, 0.35);
  }

  .dtv-sheet-count {
    font-size: 9.5px;
    font-variant-numeric: tabular-nums;
    color: #52525b;
  }

  .dtv-sheet-tab.active .dtv-sheet-count {
    color: #86efac;
  }

  /* Compact filter toolbar */
  .dtv-toolbar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 6px 10px;
    background: #141417;
    border-bottom: 1px solid rgba(255, 255, 255, 0.05);
    flex-wrap: wrap;
  }

  .dtv-search-wrap {
    position: relative;
    display: flex;
    align-items: center;
    flex: 1 1 180px;
    max-width: 300px;
    min-width: 130px;
  }

  .dtv-search-ico {
    position: absolute;
    left: 8px;
    width: 12px;
    height: 12px;
    color: #52525b;
    pointer-events: none;
  }

  .dtv-search-input {
    width: 100%;
    height: 24px;
    padding: 0 22px 0 26px;
    border-radius: 6px;
    border: 1px solid rgba(255, 255, 255, 0.06);
    background: #0e0e11;
    box-shadow: inset 0 1px 3px rgba(0, 0, 0, 0.55);
    color: #e4e4e7;
    font: inherit;
    font-size: 11.5px;
    outline: none;
    transition: border-color 140ms ease;
  }

  .dtv-search-input::placeholder {
    color: #52525b;
  }

  .dtv-search-input:focus {
    border-color: rgba(255, 255, 255, 0.18);
  }

  .dtv-clear-x {
    position: absolute;
    right: 4px;
    width: 16px;
    height: 16px;
    border: none;
    border-radius: 4px;
    background: transparent;
    color: #71717a;
    font-size: 13px;
    line-height: 1;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    cursor: pointer;
  }

  .dtv-clear-x:hover {
    color: #f4f4f5;
  }

  .dtv-toolbar-actions {
    display: flex;
    align-items: center;
    gap: 6px;
    flex: 0 0 auto;
  }

  .dtv-tool-btn {
    height: 24px;
    padding: 0 8px;
    border-radius: 6px;
    border: 1px solid rgba(255, 255, 255, 0.06);
    background: #18181c;
    color: #8b8b96;
    display: inline-flex;
    align-items: center;
    gap: 5px;
    font: inherit;
    font-size: 9.5px;
    font-weight: 600;
    letter-spacing: 0.1em;
    cursor: pointer;
    user-select: none;
    transition: color 140ms ease, border-color 140ms ease, background-color 140ms ease;
  }

  .dtv-tool-btn svg {
    width: 11px;
    height: 11px;
  }

  .dtv-tool-btn:hover {
    color: #e4e4e7;
    border-color: rgba(255, 255, 255, 0.14);
  }

  .dtv-tool-btn.active {
    color: #93c5fd;
    border-color: rgba(96, 165, 250, 0.3);
    background: rgba(96, 165, 250, 0.09);
  }

  .dtv-tool-btn.reset {
    color: #fb923c;
    border-color: rgba(251, 146, 60, 0.25);
  }

  .dtv-tool-btn.reset:hover {
    color: #fdba74;
    border-color: rgba(251, 146, 60, 0.45);
  }

  .dtv-tool-btn.copied {
    color: #86efac;
    border-color: rgba(74, 222, 128, 0.3);
  }

  .dtv-badge {
    min-width: 14px;
    height: 14px;
    padding: 0 3px;
    border-radius: 999px;
    background: rgba(96, 165, 250, 0.22);
    color: #bfdbfe;
    font-size: 9px;
    font-variant-numeric: tabular-nums;
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }

  /* Scrollable table viewport */
  .dtv-scroll {
    overflow: auto;
    max-height: var(--dtv-max-h, 420px);
    background: #101013;
  }

  .dtv-scroll::-webkit-scrollbar,
  .dtv-sheets::-webkit-scrollbar,
  .dtv-raw::-webkit-scrollbar {
    width: 6px;
    height: 6px;
  }

  .dtv-scroll::-webkit-scrollbar-track,
  .dtv-sheets::-webkit-scrollbar-track,
  .dtv-raw::-webkit-scrollbar-track {
    background: transparent;
  }

  .dtv-scroll::-webkit-scrollbar-thumb,
  .dtv-sheets::-webkit-scrollbar-thumb,
  .dtv-raw::-webkit-scrollbar-thumb {
    background: #27272a;
    border-radius: 3px;
  }

  .dtv-scroll::-webkit-scrollbar-thumb:hover,
  .dtv-raw::-webkit-scrollbar-thumb:hover {
    background: #3f3f46;
  }

  .dtv-table {
    width: max-content;
    min-width: 100%;
    border-collapse: separate;
    border-spacing: 0;
    margin: 0;
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    font-size: 12px;
    line-height: 1.45;
  }

  .dtv-table thead {
    position: sticky;
    top: 0;
    z-index: 2;
  }

  .dtv-th-num,
  .dtv-th {
    padding: 0;
    background: #16161a;
    border: none;
    border-bottom: 1px solid rgba(255, 255, 255, 0.08);
    border-right: 1px solid rgba(255, 255, 255, 0.05);
    text-align: left;
    font-weight: 500;
    color: #d4d4d8;
    vertical-align: middle;
  }

  .dtv-th:last-child {
    border-right: none;
  }

  .dtv-th-num {
    width: 38px;
    min-width: 38px;
    padding: 6px 8px;
    text-align: right;
    font-size: 10px;
    color: #52525b;
    user-select: none;
    position: sticky;
    left: 0;
    z-index: 3;
  }

  .dtv-th-btn {
    width: 100%;
    padding: 7px 10px;
    border: none;
    background: transparent;
    color: #c4c4cc;
    font: inherit;
    font-size: 11.5px;
    font-weight: 600;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    cursor: pointer;
    text-align: left;
    white-space: nowrap;
    user-select: none;
    transition: background-color 120ms ease, color 120ms ease;
  }

  .dtv-th.numeric .dtv-th-btn {
    justify-content: flex-end;
    text-align: right;
  }

  .dtv-th-btn:hover {
    background: rgba(255, 255, 255, 0.04);
    color: #fafafa;
  }

  .dtv-th.sorted .dtv-th-btn {
    color: #f4f4f5;
    background: rgba(96, 165, 250, 0.06);
  }

  .dtv-th-text {
    overflow: hidden;
    text-overflow: ellipsis;
    max-width: 280px;
  }

  .dtv-sort-ico {
    width: 12px;
    height: 12px;
    flex: 0 0 auto;
    color: #3f3f46;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    transition: color 140ms ease, filter 140ms ease;
  }

  .dtv-th-btn:hover .dtv-sort-ico {
    color: #8b8b96;
  }

  .dtv-sort-ico.active {
    color: #60a5fa;
    filter: drop-shadow(0 0 4px rgba(96, 165, 250, 0.6));
  }

  .dtv-sort-ico svg {
    width: 12px;
    height: 12px;
  }

  /* Per-column filter row */
  .dtv-filter-cell {
    padding: 4px 6px;
    background: #131317;
    border: none;
    border-bottom: 1px solid rgba(255, 255, 255, 0.07);
    border-right: 1px solid rgba(255, 255, 255, 0.04);
  }

  .dtv-filter-cell:last-child {
    border-right: none;
  }

  .dtv-th-num.filter-gutter {
    background: #131317;
    border-bottom: 1px solid rgba(255, 255, 255, 0.07);
  }

  .dtv-col-input {
    width: 100%;
    min-width: 84px;
    height: 22px;
    padding: 0 6px;
    border-radius: 4px;
    border: 1px solid rgba(255, 255, 255, 0.06);
    background: #0c0c0f;
    color: #e4e4e7;
    font-family: inherit;
    font-size: 11px;
    outline: none;
    transition: border-color 140ms ease;
  }

  .dtv-col-input::placeholder {
    color: #46464f;
  }

  .dtv-col-input:focus {
    border-color: rgba(96, 165, 250, 0.45);
  }

  /* Body rows */
  .dtv-row:nth-child(even) .dtv-cell {
    background: rgba(255, 255, 255, 0.012);
  }

  .dtv-row:nth-child(even) .dtv-row-num {
    background: #131317;
  }

  .dtv-row:hover .dtv-cell {
    background: rgba(255, 255, 255, 0.04);
  }

  .dtv-row:hover .dtv-row-num {
    background: #19191e;
  }

  .dtv-row-num {
    padding: 5px 8px;
    border: none;
    border-bottom: 1px solid rgba(255, 255, 255, 0.04);
    border-right: 1px solid rgba(255, 255, 255, 0.05);
    text-align: right;
    font-size: 10.5px;
    font-variant-numeric: tabular-nums;
    color: #52525b;
    background: #101013;
    user-select: none;
    position: sticky;
    left: 0;
    z-index: 1;
  }

  .dtv-cell {
    padding: 5px 10px;
    border: none;
    border-bottom: 1px solid rgba(255, 255, 255, 0.04);
    border-right: 1px solid rgba(255, 255, 255, 0.04);
    color: #e4e4e7;
    max-width: 380px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    vertical-align: top;
  }

  .dtv-cell:last-child {
    border-right: none;
  }

  .dtv-table.wrap .dtv-cell {
    white-space: pre-wrap;
    word-break: break-word;
    max-width: 440px;
  }

  .dtv-cell.numeric {
    text-align: right;
    font-variant-numeric: tabular-nums;
    color: #d4d4dc;
  }

  .dtv-cell.empty {
    color: #3f3f46;
  }

  .dtv-no-match,
  .dtv-empty {
    padding: 20px 14px;
    text-align: center;
    font-family: inherit;
    font-size: 12px;
    color: #71717a;
    border: none;
  }

  .dtv-inline-reset {
    margin-left: 8px;
    padding: 2px 8px;
    border-radius: 5px;
    border: 1px solid rgba(96, 165, 250, 0.25);
    background: rgba(96, 165, 250, 0.08);
    color: #93c5fd;
    font: inherit;
    font-size: 11px;
    cursor: pointer;
  }

  .dtv-inline-reset:hover {
    background: rgba(96, 165, 250, 0.16);
  }

  .dtv-footer {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    padding: 6px 10px;
    background: #141417;
    border-top: 1px solid rgba(255, 255, 255, 0.06);
    font-size: 10.5px;
    color: #71717a;
    user-select: none;
  }

  .dtv-foot-info {
    font-variant-numeric: tabular-nums;
  }

  .dtv-trunc-note {
    color: #fbbf24;
    margin-left: 4px;
  }

  .dtv-pager {
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }

  .dtv-page-btn {
    height: 20px;
    padding: 0 7px;
    border-radius: 5px;
    border: 1px solid rgba(255, 255, 255, 0.08);
    background: #18181c;
    color: #a1a1aa;
    font: inherit;
    font-size: 9.5px;
    font-weight: 600;
    letter-spacing: 0.1em;
    cursor: pointer;
  }

  .dtv-page-btn:hover:not(:disabled) {
    color: #f4f4f5;
    border-color: rgba(255, 255, 255, 0.16);
  }

  .dtv-page-btn:disabled {
    opacity: 0.35;
    cursor: default;
  }

  .dtv-page-num {
    font-variant-numeric: tabular-nums;
    color: #a1a1aa;
  }

  .dtv-raw {
    margin: 0;
    padding: 12px 14px;
    max-height: var(--dtv-max-h, 420px);
    overflow: auto;
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    font-size: 12.5px;
    line-height: 1.55;
    color: #e4e4e7;
    background: #101013;
  }
</style>
