export type TabularFormat = 'csv' | 'tsv' | 'xlsx';

export interface TabularSheet {
  name: string;
  headers: string[];
  rows: string[][];
  totalRows: number;
  truncated: boolean;
}

export interface TabularDataset {
  format: TabularFormat;
  fileName?: string;
  sheets: TabularSheet[];
  raw?: string;
  size?: number;
}

export type SortDirection = 'asc' | 'desc';

export interface SortSpec {
  colIndex: number;
  direction: SortDirection;
}

export interface IndexedTableRow {
  originalIndex: number;
  cells: readonly string[];
}

export interface TabularFenceMeta {
  format: TabularFormat;
  label: string;
  filePath?: string;
  lineRange?: string;
}

export type MarkdownSegment =
  | { kind: 'markdown'; text: string }
  | {
      kind: 'table';
      format: TabularFormat;
      label: string;
      filePath?: string;
      lineRange?: string;
      raw: string;
      sheet: TabularSheet;
    };

export const detectTabularFormatFromPath = (pathOrName: string): TabularFormat | null => {
  const clean = pathOrName.trim().replace(/^["'`(<]+|["'`)>]+$/g, '');
  const match = clean.match(/\.([a-z0-9]+)(?:[#?].*)?$/i);
  if (!match) return null;
  const ext = match[1].toLowerCase();
  if (ext === 'csv' || ext === 'tsv' || ext === 'xlsx') {
    return ext;
  }
  return null;
};

export const isTabularAttachment = (name: string, mimeType?: string): boolean => {
  if (detectTabularFormatFromPath(name) !== null) return true;
  const mime = (mimeType ?? '').toLowerCase();
  return (
    mime === 'text/csv' ||
    mime === 'text/tab-separated-values' ||
    mime.includes('spreadsheetml.sheet')
  );
};

export interface RawBackendTableSheet {
  name?: string;
  headers?: string[] | null;
  rows?: Array<string[] | null> | null;
  totalRows?: number;
  truncated?: boolean;
}

export interface RawBackendTableData {
  format?: string;
  fileName?: string;
  sheets?: RawBackendTableSheet[] | null;
  raw?: string;
  size?: number;
}

export const normalizeBackendTableData = (
  data: RawBackendTableData | null | undefined,
): TabularDataset | null => {
  if (!data) return null;
  const rawFmt = (data.format ?? '').toLowerCase();
  const format: TabularFormat =
    rawFmt === 'csv' || rawFmt === 'tsv' || rawFmt === 'xlsx' ? rawFmt : 'csv';
  const rawSheets = data.sheets ?? [];
  if (rawSheets.length === 0) return null;

  const sheets: TabularSheet[] = rawSheets.map((sh, idx) => {
    const headers = (sh.headers ?? []).map((h, i) => h || `Column ${i + 1}`);
    const rows = (sh.rows ?? []).map((r) => (r ?? []).map((cell) => cell ?? ''));
    return {
      name: sh.name || `Sheet${idx + 1}`,
      headers,
      rows,
      totalRows: typeof sh.totalRows === 'number' ? sh.totalRows : rows.length,
      truncated: Boolean(sh.truncated),
    };
  });

  return {
    format,
    fileName: data.fileName,
    sheets,
    raw: data.raw,
    size: data.size,
  };
};

/**
 * Recognizes fenced code block info strings representing CSV, TSV, or XLSX data:
 * - `csv`, `tsv`, `csv title="report.csv"`
 * - `1:12:layers/modl/.../multi_metric_names.tsv` (Cursor code-block citation syntax)
 * - `path/to/file.csv`, `data.tsv`, `csv:path/to/file.csv`, `tsv:metrics.tsv`
 */
export const detectTabularFence = (infoString: string): TabularFenceMeta | null => {
  const trimmed = infoString.trim();
  if (!trimmed) return null;
  const firstToken = trimmed.split(/\s+/)[0];
  const lowerToken = firstToken.toLowerCase();

  if (lowerToken === 'csv' || lowerToken === 'tsv') {
    return {
      format: lowerToken,
      label: trimmed,
    };
  }

  // `csv:path/to/file.csv` or `tsv:file.tsv`
  const prefixMatch = firstToken.match(/^(csv|tsv):(.+)$/i);
  if (prefixMatch) {
    const fmt = prefixMatch[1].toLowerCase() as TabularFormat;
    const fp = prefixMatch[2].trim();
    return {
      format: fmt,
      label: trimmed,
      filePath: fp || undefined,
    };
  }

  // Cursor citation format: `startLine:endLine:path/to/file.tsv`
  const rangeMatch = firstToken.match(/^(\d+:\d+):(.+)$/);
  if (rangeMatch) {
    const lineRange = rangeMatch[1];
    const filePath = rangeMatch[2].trim();
    const fmt = detectTabularFormatFromPath(filePath);
    if (fmt) {
      return {
        format: fmt,
        label: trimmed,
        filePath,
        lineRange,
      };
    }
  }

  // Direct file path info string: `data/metrics.tsv` or `report.csv`
  const directFmt = detectTabularFormatFromPath(firstToken);
  if (directFmt) {
    return {
      format: directFmt,
      label: trimmed,
      filePath: firstToken,
    };
  }

  return null;
};

const isBlankRow = (row: readonly string[]): boolean => {
  for (let i = 0; i < row.length; i++) {
    if (row[i].trim() !== '') return false;
  }
  return true;
};

/**
 * RFC 4180 compliant CSV / TSV parser supporting quoted fields, escaped quotes,
 * embedded newlines, UTF-8 BOM, CRLF/LF/CR line endings, and ragged rows.
 */
export const parseDelimitedText = (
  rawInput: string,
  delimiter: ',' | '\t',
  sheetName?: string,
): TabularSheet => {
  const input = rawInput.startsWith('\uFEFF') ? rawInput.slice(1) : rawInput;
  const parsedRows: string[][] = [];
  let row: string[] = [];
  let field = '';
  let inQuotes = false;
  let fieldStart = true;

  for (let i = 0; i < input.length; i++) {
    const ch = input[i];
    if (inQuotes) {
      if (ch === '"') {
        if (input[i + 1] === '"') {
          field += '"';
          i++;
        } else {
          inQuotes = false;
        }
      } else {
        field += ch;
      }
      continue;
    }

    if (fieldStart && ch === '"') {
      inQuotes = true;
      fieldStart = false;
      continue;
    }

    if (ch === delimiter) {
      row.push(field);
      field = '';
      fieldStart = true;
      continue;
    }

    if (ch === '\r' || ch === '\n') {
      if (ch === '\r' && input[i + 1] === '\n') {
        i++;
      }
      row.push(field);
      if (!isBlankRow(row)) {
        parsedRows.push(row);
      }
      row = [];
      field = '';
      fieldStart = true;
      continue;
    }

    field += ch;
    fieldStart = false;
  }

  // Flush final field/row if non-empty.
  if (field !== '' || row.length > 0) {
    row.push(field);
    if (!isBlankRow(row)) {
      parsedRows.push(row);
    }
  }

  const name = sheetName || (delimiter === '\t' ? 'TSV' : 'CSV');
  if (parsedRows.length === 0) {
    return { name, headers: [], rows: [], totalRows: 0, truncated: false };
  }

  // Determine effective column width ignoring trailing all-empty columns.
  let colCount = 0;
  for (const r of parsedRows) {
    let lastNonEmpty = -1;
    for (let c = r.length - 1; c >= 0; c--) {
      if (r[c].trim() !== '') {
        lastNonEmpty = c;
        break;
      }
    }
    if (lastNonEmpty + 1 > colCount) {
      colCount = lastNonEmpty + 1;
    }
  }
  if (colCount === 0) {
    return { name, headers: [], rows: [], totalRows: 0, truncated: false };
  }

  const rawHeader = parsedRows[0];
  const headers: string[] = [];
  for (let c = 0; c < colCount; c++) {
    const h = (rawHeader[c] ?? '').trim();
    headers.push(h || `Column ${c + 1}`);
  }

  const rows: string[][] = [];
  for (let r = 1; r < parsedRows.length; r++) {
    const src = parsedRows[r];
    const norm = new Array<string>(colCount);
    for (let c = 0; c < colCount; c++) {
      norm[c] = src[c] ?? '';
    }
    rows.push(norm);
  }

  return {
    name,
    headers,
    rows,
    totalRows: rows.length,
    truncated: false,
  };
};

const pickDelimiterForBody = (format: TabularFormat, body: string): ',' | '\t' => {
  if (format === 'tsv') return '\t';
  if (format === 'csv') return ',';
  const firstLine = body.split(/\r?\n/, 1)[0] ?? '';
  return firstLine.includes('\t') ? '\t' : ',';
};

/**
 * Splits markdown into normal markdown chunks and tabular fenced code blocks
 * so ChatFeed can mount interactive DataTableViewer components without breaking
 * standard markdown rendering or streaming.
 */
export const splitMarkdownSegments = (source: string): MarkdownSegment[] => {
  if (!source) return [];

  const lines = source.split(/\r?\n/);
  const segments: MarkdownSegment[] = [];
  let mdLines: string[] = [];

  const flushMarkdown = (): void => {
    if (mdLines.length === 0) return;
    const text = mdLines.join('\n');
    if (text.length > 0) {
      const prev = segments[segments.length - 1];
      if (prev && prev.kind === 'markdown') {
        prev.text += '\n' + text;
      } else {
        segments.push({ kind: 'markdown', text });
      }
    }
    mdLines = [];
  };

  let i = 0;
  while (i < lines.length) {
    const line = lines[i];
    const openMatch = line.match(/^ {0,3}(`{3,}|~{3,})(.*)$/);
    if (!openMatch) {
      mdLines.push(line);
      i++;
      continue;
    }

    const fenceMarker = openMatch[1];
    const fenceChar = fenceMarker[0];
    const fenceLen = fenceMarker.length;
    const info = openMatch[2].trim();

    // Backtick fences cannot contain backticks in the info string per CommonMark.
    if (fenceChar === '`' && info.includes('`')) {
      mdLines.push(line);
      i++;
      continue;
    }

    const closePattern = new RegExp(`^ {0,3}${fenceChar}{${fenceLen},}[ \\t]*$`);
    const bodyLines: string[] = [];
    let j = i + 1;
    let foundClose = false;
    while (j < lines.length) {
      if (closePattern.test(lines[j])) {
        foundClose = true;
        break;
      }
      bodyLines.push(lines[j]);
      j++;
    }

    const meta = detectTabularFence(info);
    if (meta) {
      const body = bodyLines.join('\n');
      const delimiter = pickDelimiterForBody(meta.format, body);
      const sheet = parseDelimitedText(body, delimiter, meta.filePath?.split(/[\\/]/).pop());
      const hasValidTable =
        sheet.headers.length >= 2 || (sheet.headers.length === 1 && sheet.rows.length > 0);
      if (hasValidTable) {
        flushMarkdown();
        segments.push({
          kind: 'table',
          format: meta.format,
          label: meta.label,
          filePath: meta.filePath,
          lineRange: meta.lineRange,
          raw: body,
          sheet,
        });
        i = foundClose ? j + 1 : j;
        continue;
      }
    }

    // Keep non-tabular (or not-yet-parseable) fenced block verbatim in markdown.
    for (let k = i; k <= (foundClose ? j : j - 1); k++) {
      mdLines.push(lines[k]);
    }
    i = foundClose ? j + 1 : j;
  }

  flushMarkdown();
  return segments;
};

/**
 * Extracts a CSV/TSV table from an agent tool output (e.g. Read tool on a .csv/.tsv file),
 * safely stripping sequential line-number prefixes like `1: ...` or `     1→...`.
 */
export const parseToolTabularOutput = (
  toolSummary: string,
  output: string,
): { format: 'csv' | 'tsv'; label: string; raw: string; sheet: TabularSheet } | null => {
  if (!toolSummary || !output) return null;
  const pathMatch = toolSummary.match(/([^\s"'`()[\]]+\.(?:csv|tsv))\b/i);
  if (!pathMatch) return null;
  const filePath = pathMatch[1];
  const format = detectTabularFormatFromPath(filePath);
  if (format !== 'csv' && format !== 'tsv') return null;

  let lines = output.replace(/\r\n/g, '\n').split('\n');
  if (lines.length > 0 && /^Showing lines \d+-\d+ of \d+/i.test(lines[0].trim())) {
    lines = lines.slice(1);
  }

  // Strip sequential read-file line prefixes only when lines clearly have monotonic line numbers.
  const nonEmpty = lines.filter((l) => l.trim() !== '');
  if (nonEmpty.length >= 2) {
    const numbered = nonEmpty.map((l) => l.match(/^\s*(\d+)(?:: |→|\| )(.*)$/));
    if (numbered.every((m) => m !== null)) {
      let monotonic = true;
      for (let k = 1; k < numbered.length; k++) {
        const prevNum = Number(numbered[k - 1]![1]);
        const curNum = Number(numbered[k]![1]);
        if (curNum !== prevNum + 1) {
          monotonic = false;
          break;
        }
      }
      if (monotonic) {
        lines = lines.map((l) => {
          const m = l.match(/^\s*\d+(?:: |→|\| )(.*)$/);
          return m ? m[1] : l;
        });
      }
    }
  }

  const raw = lines.join('\n').trim();
  if (!raw) return null;
  const sheet = parseDelimitedText(raw, format === 'tsv' ? '\t' : ',', filePath.split(/[\\/]/).pop());
  if (sheet.headers.length < 2 || sheet.rows.length === 0) return null;
  return { format, label: filePath, raw, sheet };
};

/**
 * Extracts a .xlsx file path referenced in a tool summary (e.g., Read/Write tool on a spreadsheet).
 */
export const extractXlsxPathFromSummary = (toolSummary: string): string | null => {
  if (!toolSummary) return null;
  const match = toolSummary.match(/([^\s"'`()[\]]+\.xlsx)\b/i);
  return match ? match[1] : null;
};

/**
 * Parses numeric values including commas, currency signs, percent suffix, and accounting negatives.
 */
export const parseComparableNumber = (raw: string): number | null => {
  const s = raw.trim();
  if (!s) return null;
  // Accounting negative: ($1,234.50) or (42)
  let body = s;
  let negative = false;
  if (body.startsWith('(') && body.endsWith(')') && body.length > 2) {
    negative = true;
    body = body.slice(1, -1).trim();
  }
  // Strip optional leading currency symbol and trailing percent sign.
  body = body.replace(/^[$€£¥]\s*/, '').replace(/\s*%$/, '');
  if (!body) return null;
  // Reject dates or delimited identifiers quickly.
  if (!/^[+-]?(?:\d{1,3}(?:,\d{3})+|\d+)(?:\.\d+)?(?:[eE][+-]?\d+)?$|^[+-]?\.\d+(?:[eE][+-]?\d+)?$/.test(body)) {
    return null;
  }
  const num = Number(body.replace(/,/g, ''));
  if (!Number.isFinite(num)) return null;
  return negative ? -Math.abs(num) : num;
};

export const inferNumericColumns = (
  rows: readonly (readonly string[])[],
  colCount: number,
): boolean[] => {
  const result = new Array<boolean>(colCount).fill(false);
  const sampleLimit = Math.min(rows.length, 200);
  for (let c = 0; c < colCount; c++) {
    let nonEmpty = 0;
    let numeric = 0;
    for (let r = 0; r < sampleLimit; r++) {
      const val = (rows[r]?.[c] ?? '').trim();
      if (!val) continue;
      nonEmpty++;
      if (parseComparableNumber(val) !== null) {
        numeric++;
      }
    }
    result[c] = nonEmpty > 0 && numeric / nonEmpty >= 0.85;
  }
  return result;
};

export const cycleSort = (current: SortSpec | null, colIndex: number): SortSpec | null => {
  if (!current || current.colIndex !== colIndex) {
    return { colIndex, direction: 'asc' };
  }
  if (current.direction === 'asc') {
    return { colIndex, direction: 'desc' };
  }
  return null;
};

const matchesCellFilter = (cellValue: string, rawFilter: string): boolean => {
  const filter = rawFilter.trim();
  if (!filter) return true;

  // Support simple numeric / exact operators in column filters: >=, <=, !=, >, <, =
  const opMatch = filter.match(/^(>=|<=|!=|>|<|=)\s*(.+)$/);
  if (opMatch) {
    const op = opMatch[1];
    const rhsRaw = opMatch[2].trim();
    const rhsNum = parseComparableNumber(rhsRaw);
    const lhsNum = parseComparableNumber(cellValue);
    if (rhsNum !== null && (op === '>' || op === '<' || op === '>=' || op === '<=')) {
      if (lhsNum === null) return false;
      if (op === '>') return lhsNum > rhsNum;
      if (op === '<') return lhsNum < rhsNum;
      if (op === '>=') return lhsNum >= rhsNum;
      return lhsNum <= rhsNum;
    }
    if (op === '=') {
      if (lhsNum !== null && rhsNum !== null) return lhsNum === rhsNum;
      return cellValue.trim().toLowerCase() === rhsRaw.toLowerCase();
    }
    if (op === '!=') {
      if (lhsNum !== null && rhsNum !== null) return lhsNum !== rhsNum;
      return cellValue.trim().toLowerCase() !== rhsRaw.toLowerCase();
    }
  }

  return cellValue.toLowerCase().includes(filter.toLowerCase());
};

export const filterTableRows = (
  rows: readonly (readonly string[])[],
  globalQuery: string,
  columnFilters: Readonly<Record<number, string>>,
): IndexedTableRow[] => {
  const globalTerms = globalQuery
    .trim()
    .toLowerCase()
    .split(/\s+/)
    .filter(Boolean);

  const activeColFilters: Array<[number, string]> = [];
  for (const [key, val] of Object.entries(columnFilters)) {
    if (val && val.trim() !== '') {
      const colIdx = Number(key);
      if (Number.isInteger(colIdx) && colIdx >= 0) {
        activeColFilters.push([colIdx, val]);
      }
    }
  }

  const out: IndexedTableRow[] = [];
  for (let i = 0; i < rows.length; i++) {
    const cells = rows[i];

    let colOk = true;
    for (let f = 0; f < activeColFilters.length; f++) {
      const [colIdx, pattern] = activeColFilters[f];
      if (!matchesCellFilter(cells[colIdx] ?? '', pattern)) {
        colOk = false;
        break;
      }
    }
    if (!colOk) continue;

    if (globalTerms.length > 0) {
      let allTermsMatch = true;
      for (let t = 0; t < globalTerms.length; t++) {
        const term = globalTerms[t];
        let foundInRow = false;
        for (let c = 0; c < cells.length; c++) {
          if ((cells[c] ?? '').toLowerCase().includes(term)) {
            foundInRow = true;
            break;
          }
        }
        if (!foundInRow) {
          allTermsMatch = false;
          break;
        }
      }
      if (!allTermsMatch) continue;
    }

    out.push({ originalIndex: i, cells });
  }
  return out;
};

const ISO_DATE_RE = /^\d{4}-\d{2}-\d{2}(?:[ T]\d{2}:\d{2}(?::\d{2})?)?$/;

export const sortTableRows = (
  rows: readonly IndexedTableRow[],
  sort: SortSpec | null,
): IndexedTableRow[] => {
  if (!sort) return [...rows];
  const { colIndex, direction } = sort;
  const mul = direction === 'asc' ? 1 : -1;

  return [...rows].sort((a, b) => {
    const av = (a.cells[colIndex] ?? '').trim();
    const bv = (b.cells[colIndex] ?? '').trim();
    const aEmpty = av === '';
    const bEmpty = bv === '';
    // Keep empty values at the bottom regardless of sort direction.
    if (aEmpty && bEmpty) return a.originalIndex - b.originalIndex;
    if (aEmpty) return 1;
    if (bEmpty) return -1;

    const an = parseComparableNumber(av);
    const bn = parseComparableNumber(bv);
    if (an !== null && bn !== null) {
      if (an !== bn) return (an - bn) * mul;
      return a.originalIndex - b.originalIndex;
    }

    if (ISO_DATE_RE.test(av) && ISO_DATE_RE.test(bv)) {
      if (av !== bv) return (av < bv ? -1 : 1) * mul;
      return a.originalIndex - b.originalIndex;
    }

    const cmp = av.localeCompare(bv, undefined, { numeric: true, sensitivity: 'base' });
    if (cmp !== 0) return cmp * mul;
    return a.originalIndex - b.originalIndex;
  });
};

export const queryTableRows = (
  rows: readonly (readonly string[])[],
  globalQuery: string,
  columnFilters: Readonly<Record<number, string>>,
  sort: SortSpec | null,
): IndexedTableRow[] => {
  const filtered = filterTableRows(rows, globalQuery, columnFilters);
  return sortTableRows(filtered, sort);
};

const escapeDelimitedCell = (value: string, delimiter: ',' | '\t'): string => {
  if (
    value.includes(delimiter) ||
    value.includes('"') ||
    value.includes('\n') ||
    value.includes('\r')
  ) {
    return `"${value.replace(/"/g, '""')}"`;
  }
  return value;
};

export const serializeSheet = (
  headers: readonly string[],
  rows: readonly (readonly string[])[],
  delimiter: ',' | '\t',
): string => {
  const lines: string[] = [];
  lines.push(headers.map((h) => escapeDelimitedCell(h, delimiter)).join(delimiter));
  for (const row of rows) {
    const out: string[] = [];
    for (let c = 0; c < headers.length; c++) {
      out.push(escapeDelimitedCell(row[c] ?? '', delimiter));
    }
    lines.push(out.join(delimiter));
  }
  return lines.join('\n');
};
