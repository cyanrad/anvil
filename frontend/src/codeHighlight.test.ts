import {
  computeWordDiffRanges,
  highlightCodeLines,
  highlightHunkLines,
  splitHighlightedHtmlLines,
  wrapHtmlRanges,
} from './codeHighlight.ts';

const ok = (cond: boolean, label: string): void => {
  if (!cond) throw new Error(`Assertion failed: ${label}`);
};

const stripTags = (html: string): string =>
  html
    .replace(/<[^>]+>/g, '')
    .replace(/&lt;/g, '<')
    .replace(/&gt;/g, '>')
    .replace(/&quot;/g, '"')
    .replace(/&amp;/g, '&');

// 1. splitHighlightedHtmlLines balances nested spans across newlines.
{
  const input = '<span class="hljs-comment">/* line 1\nline 2\nline 3 */</span>';
  const lines = splitHighlightedHtmlLines(input);
  ok(lines.length === 3, 'splits into 3 lines');
  ok(lines[0] === '<span class="hljs-comment">/* line 1</span>', 'closes open span on line 1');
  ok(lines[1] === '<span class="hljs-comment">line 2</span>', 'reopens and closes span on line 2');
  ok(lines[2] === '<span class="hljs-comment">line 3 */</span>', 'reopens span on line 3');
}

// 2. Highlights SQL, TypeScript, and Go code lines with hljs token spans.
{
  const sqlLines = highlightCodeLines(
    "SELECT 'car_task' :: VARCHAR(100) AS source_entity\nFROM dev_modl.fact_table -- comment",
    'layers/modl/facts/fact_car_non_transaction_streams.sql',
  );
  ok(sqlLines.length === 2, 'sql returns 2 lines');
  ok(sqlLines[0].includes('hljs-keyword'), 'sql keywords highlighted');
  ok(sqlLines[0].includes('hljs-string'), 'sql string highlighted');
  ok(sqlLines[1].includes('hljs-comment'), 'sql comment highlighted');

  const tsLines = highlightCodeLines('const total: number = 42;\n/* multi\nline */', 'src/app.ts');
  ok(tsLines.length === 3, 'ts returns 3 lines');
  ok(tsLines[0].includes('hljs-keyword'), 'ts keyword highlighted');
  ok(tsLines[1].includes('hljs-comment') && tsLines[2].includes('hljs-comment'), 'multi-line comment preserved across lines');
}

// 3. Unknown file extension safely escapes HTML without throwing.
{
  const plain = highlightCodeLines('<script>alert("x")</script>', 'notes.unknownext');
  ok(plain.length === 1, 'unknown ext returns 1 line');
  ok(!plain[0].includes('<script>'), 'raw HTML escaped');
  ok(plain[0].includes('&lt;script&gt;'), 'escaped entity present');
}

// 4. wrapHtmlRanges wraps visible text ranges cleanly across span and entity boundaries.
{
  const html = '<span class="hljs-keyword">const</span> a &lt; <span class="hljs-number">10</span>';
  // Plain text: "const a < 10" -> indices 6..12 are "a < 10"
  const wrapped = wrapHtmlRanges(html, [{ start: 6, end: 12 }], 'diff-word-add');
  ok(wrapped.includes('<mark class="diff-word-add">a &lt; </mark>'), 'marks text & entity outside span');
  ok(wrapped.includes('<span class="hljs-number"><mark class="diff-word-add">10</mark></span>'), 'reopens mark cleanly inside span');
  ok(stripTags(wrapped) === 'const a < 10', 'visible text unchanged after wrapping');
}

// 5. computeWordDiffRanges highlights changed tokens on similar lines and skips unrelated lines.
{
  const similar = computeWordDiffRanges(
    '    fcl.time_created_local :: DATE AS date_nk,',
    '    fcl.date_crm_lead_created_nk :: DATE AS date_nk,',
  );
  ok(similar.oldRanges.length === 1, 'old line marks changed identifier');
  ok(similar.newRanges.length === 1, 'new line marks changed identifier');
  ok(
    '    fcl.time_created_local :: DATE AS date_nk,'.slice(similar.oldRanges[0].start, similar.oldRanges[0].end) ===
      'time_created_local',
    'exact old token range',
  );
  ok(
    '    fcl.date_crm_lead_created_nk :: DATE AS date_nk,'.slice(similar.newRanges[0].start, similar.newRanges[0].end) ===
      'date_crm_lead_created_nk',
    'exact new token range',
  );

  const unrelated = computeWordDiffRanges('return null;', 'for (let i = 0; i < items.length; i++) {');
  ok(unrelated.oldRanges.length === 0 && unrelated.newRanges.length === 0, 'skips noisy marks on unrelated lines');
}

// 6. highlightHunkLines highlights old & new streams independently and overlays inline word-diff marks.
{
  const lines = [
    { kind: 'context', content: 'SELECT' },
    { kind: 'del', content: '  fcl.time_created_local :: DATE AS date_nk,' },
    { kind: 'add', content: '  fcl.date_crm_lead_created_nk :: DATE AS date_nk,' },
    { kind: 'context', content: 'FROM dev_modl.fact_crm_leads' },
    { kind: 'meta', content: '\\ No newline at end of file' },
  ];
  const out = highlightHunkLines(lines, 'layers/modl/query.sql');
  ok(out.length === 5, 'returns one HTML line per diff line');
  ok(out[0].includes('hljs-keyword'), 'context SQL keyword highlighted');
  ok(out[1].includes('hljs-keyword') && out[1].includes('diff-word-del'), 'del line has both syntax & word-diff');
  ok(out[2].includes('hljs-keyword') && out[2].includes('diff-word-add'), 'add line has both syntax & word-diff');
  ok(stripTags(out[1]) === lines[1].content, 'del line visible text preserved');
  ok(stripTags(out[2]) === lines[2].content, 'add line visible text preserved');
  ok(out[4] === '\\ No newline at end of file', 'meta line escaped cleanly');
}

console.log('codeHighlight tests passed');
