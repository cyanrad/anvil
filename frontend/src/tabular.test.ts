import {
  cycleSort,
  detectTabularFence,
  detectTabularFormatFromPath,
  extractXlsxPathFromSummary,
  inferNumericColumns,
  isTabularAttachment,
  normalizeBackendTableData,
  parseComparableNumber,
  parseDelimitedText,
  parseToolTabularOutput,
  queryTableRows,
  serializeSheet,
  splitMarkdownSegments,
} from './tabular.ts';

const ok = (cond: boolean, label: string): void => {
  if (!cond) throw new Error(`Assertion failed: ${label}`);
};

const eq = (actual: unknown, expected: unknown, label: string): void => {
  if (actual !== expected) {
    throw new Error(`Assertion failed (${label}): expected ${JSON.stringify(expected)}, got ${JSON.stringify(actual)}`);
  }
};

// 1. Fence detection handles csv, tsv, file paths, and Cursor start:end:path.tsv citations.
{
  const cursorTsv = detectTabularFence(
    '1:12:layers/modl/facts/fact_car_transaction_streams/multi_metric_names.tsv',
  );
  ok(cursorTsv !== null, 'detects Cursor TSV citation');
  eq(cursorTsv!.format, 'tsv', 'Cursor citation format is tsv');
  eq(cursorTsv!.lineRange, '1:12', 'extracts lineRange');
  eq(
    cursorTsv!.filePath,
    'layers/modl/facts/fact_car_transaction_streams/multi_metric_names.tsv',
    'extracts filePath',
  );

  eq(detectTabularFence('csv')?.format, 'csv', 'detects bare csv');
  eq(detectTabularFence('TSV')?.format, 'tsv', 'detects uppercase TSV');
  eq(detectTabularFence('reports/q4.csv')?.format, 'csv', 'detects csv path');
  eq(detectTabularFence('csv:data/sales.csv')?.format, 'csv', 'detects prefixed csv path');
  eq(detectTabularFence('1:20:sheets/summary.xlsx')?.format, 'xlsx', 'detects xlsx citation');
  eq(detectTabularFence('typescript'), null, 'ignores non-tabular fence');
  eq(detectTabularFence(''), null, 'ignores empty fence');
  eq(detectTabularFormatFromPath('Report.XLSX'), 'xlsx', 'case-insensitive path format');
}

// 2. RFC 4180 CSV & TSV parsing (quotes, escaped quotes, embedded commas/newlines, BOM, ragged rows).
{
  const csv = '\uFEFFid,name,notes,amount\r\n1,"Smith, Alice","Line 1\n""quoted""","$1,250.50"\r\n2,Bob,plain\r\n';
  const sheet = parseDelimitedText(csv, ',');
  eq(sheet.headers.length, 4, 'csv header count');
  eq(sheet.rows.length, 2, 'csv row count');
  eq(sheet.rows[0][1], 'Smith, Alice', 'quoted comma preserved');
  eq(sheet.rows[0][2], 'Line 1\n"quoted"', 'escaped quote and newline preserved');
  eq(sheet.rows[0][3], '$1,250.50', 'trailing value preserved');
  eq(sheet.rows[1][3], '', 'ragged row padded to header length');

  const tsv = [
    'transaction_metric_sk\ttransaction_metric_nk\ttransaction_metric_name',
    'empg|mea|ae|managed_success_fee\tmanaged_success|managed_success_fee\tManaged Success Fee',
    'empg|mea|ae|retail_revenue\tretail_revenue|retail_revenue\tRetail Revenue',
  ].join('\n');
  const tsvSheet = parseDelimitedText(tsv, '\t');
  eq(tsvSheet.headers.length, 3, 'tsv header count');
  eq(tsvSheet.rows.length, 2, 'tsv row count');
  eq(tsvSheet.rows[0][0], 'empg|mea|ae|managed_success_fee', 'pipe values preserved in tsv');
}

// 3. Markdown segmentation isolates CSV/TSV blocks while keeping surrounding markdown intact.
{
  const md = [
    'Here is the TSV snippet:',
    '',
    '```1:12:layers/modl/facts/multi_metric_names.tsv',
    'metric\tsource',
    'retail_revenue\tretail',
    'auction_fee\tauction',
    '```',
    '',
    'And a normal code block:',
    '',
    '```ts',
    'const x = 1;',
    '```',
  ].join('\n');

  const segs = splitMarkdownSegments(md);
  eq(segs.length, 3, 'splits into markdown, table, markdown');
  eq(segs[0].kind, 'markdown', 'first segment is markdown');
  eq(segs[1].kind, 'table', 'second segment is table');
  if (segs[1].kind === 'table') {
    eq(segs[1].format, 'tsv', 'table format is tsv');
    eq(segs[1].sheet.rows.length, 2, 'table parsed 2 rows');
  }
  eq(segs[2].kind, 'markdown', 'third segment keeps ts code block in markdown');
  if (segs[2].kind === 'markdown') {
    ok(segs[2].text.includes('```ts'), 'ts fence preserved verbatim');
  }
}

// 4. Tool output tabular extraction strips sequential read_file line numbers safely.
{
  const toolOut = [
    'Showing lines 1-3 of 3',
    '1: metric\tvalue',
    '2: retail\t100',
    '3: auction\t250',
  ].join('\n');
  const extracted = parseToolTabularOutput('layers/metrics.tsv', toolOut);
  ok(extracted !== null, 'extracts numbered tool TSV output');
  eq(extracted!.sheet.headers[0], 'metric', 'stripped line number from header');
  eq(extracted!.sheet.rows.length, 2, 'parsed 2 rows from tool output');
  eq(extracted!.sheet.rows[1][1], '250', 'parsed second row value');
  eq(extractXlsxPathFromSummary('Read reports/q1_2026.xlsx'), 'reports/q1_2026.xlsx', 'extracts xlsx path');
}

// 5. Numeric parsing, sorting (with empties at bottom), global + per-column filtering, and operators.
{
  eq(parseComparableNumber('$1,234.50'), 1234.5, 'currency with comma');
  eq(parseComparableNumber('(42.5)'), -42.5, 'accounting negative');
  eq(parseComparableNumber('85%'), 85, 'percentage');
  eq(parseComparableNumber('2024-01-30'), null, 'ISO date not mistaken for number');

  const rows = [
    ['Retail', '$200', '2024-02-01'],
    ['Auction', '$50', '2024-01-15'],
    ['Managed', '', '2024-03-10'],
    ['Direct', '$1,000', '2024-01-05'],
  ];

  const numericCols = inferNumericColumns(rows, 3);
  eq(numericCols[0], false, 'col 0 is text');
  eq(numericCols[1], true, 'col 1 is numeric');
  eq(numericCols[2], false, 'col 2 is date');

  // Sort numeric asc -> 50, 200, 1000, '' (empty at bottom)
  let sort = cycleSort(null, 1);
  eq(sort?.direction, 'asc', 'first click sorts asc');
  const asc = queryTableRows(rows, '', {}, sort);
  eq(asc[0].cells[0], 'Auction', 'asc 1st is $50');
  eq(asc[1].cells[0], 'Retail', 'asc 2nd is $200');
  eq(asc[2].cells[0], 'Direct', 'asc 3rd is $1,000');
  eq(asc[3].cells[0], 'Managed', 'empty stays at bottom on asc');

  // Sort numeric desc -> 1000, 200, 50, '' (empty still at bottom!)
  sort = cycleSort(sort, 1);
  eq(sort?.direction, 'desc', 'second click sorts desc');
  const desc = queryTableRows(rows, '', {}, sort);
  eq(desc[0].cells[0], 'Direct', 'desc 1st is $1,000');
  eq(desc[2].cells[0], 'Auction', 'desc 3rd is $50');
  eq(desc[3].cells[0], 'Managed', 'empty stays at bottom on desc');

  eq(cycleSort(sort, 1), null, 'third click clears sort');

  // Column operator filter (>100) + global search
  const filtered = queryTableRows(rows, '2024-01', { 1: '>100' }, null);
  eq(filtered.length, 1, 'combined global + numeric column filter');
  eq(filtered[0].cells[0], 'Direct', 'matched Direct ($1,000, 2024-01-05)');
}

// 6. Serialization escapes quotes and delimiters.
{
  const serialized = serializeSheet(['Name', 'Note'], [['A, B', 'say "hi"']], ',');
  eq(serialized, 'Name,Note\n"A, B","say ""hi"""', 'RFC 4180 CSV serialization');
}

// 7. Backend table normalization and tabular attachment detection.
{
  ok(isTabularAttachment('metrics.csv'), 'csv attachment detected');
  ok(isTabularAttachment('metrics.tsv'), 'tsv attachment detected');
  ok(isTabularAttachment('workbook.xlsx'), 'xlsx attachment detected');
  ok(!isTabularAttachment('photo.png', 'image/png'), 'png not tabular');

  const norm = normalizeBackendTableData({
    format: 'xlsx',
    fileName: 'report.xlsx',
    sheets: [{ name: 'Sheet1', headers: ['A', ''], rows: [['1', '2'], null], totalRows: 2, truncated: false }],
  });
  ok(norm !== null, 'normalizes backend TableData');
  eq(norm!.sheets[0].headers[1], 'Column 2', 'fills blank backend header');
  eq(norm!.sheets[0].rows[1].length, 0, 'handles null row safely');
}

console.log('tabular tests passed');
