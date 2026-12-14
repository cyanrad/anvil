import hljs from 'highlight.js/lib/common';
import { renderMarkdown } from './markdown.ts';

const ok = (cond: boolean, label: string): void => {
  if (!cond) throw new Error(`Assertion failed: ${label}`);
};

// 1. Escapes raw HTML safely.
{
  const out = renderMarkdown('<script>alert(1)</script>');
  ok(!out.includes('<script>'), 'raw script tag escaped');
  ok(out.includes('&lt;script&gt;'), 'escaped script literal present');
}

// 2. Highlights known languages & aliases (e.g. svelte -> xml, ts -> typescript) without highlightAuto.
{
  const tsOut = renderMarkdown('```ts\nconst x: number = 42;\n```');
  ok(tsOut.includes('md-code-head'), 'language header rendered');
  ok(tsOut.includes('md-code-copy'), 'copy button rendered on labeled code block');
  ok(tsOut.includes('hljs-keyword') || tsOut.includes('hljs-number'), 'typescript syntax highlighted');

  const svelteOut = renderMarkdown('```svelte\n<div class="box">{value}</div>\n```');
  ok(svelteOut.includes('SVELTE'), 'svelte label preserved');
  ok(svelteOut.includes('hljs-tag'), 'svelte highlighted via xml alias');

  const plainOut = renderMarkdown('```\nplain <output> & text\n```');
  ok(plainOut.includes('md-code-head'), 'unlabeled block renders header for copy button');
  ok(plainOut.includes('md-code-copy'), 'unlabeled block includes copy button');
  ok(plainOut.includes('plain &lt;output&gt; &amp; text'), 'unlabeled block safely escaped');
}

// 3. Memoization returns identical HTML rapidly on repeated renders of long threads.
{
  const sample = '# Heading\n\n- item 1\n- item 2\n\n```go\nfunc main() { println("hi") }\n```';
  const first = renderMarkdown(sample);
  const second = renderMarkdown(sample);
  ok(first === second, 'cached markdown matches first render');
}

// Open fences stream escaped text. A stopped reply must still get the normal
// final render even if the source did not change between the two calls.
{
  const open = '```ts\nconst s = "<script>&";';
  const live = renderMarkdown(open, true);
  ok(live.includes('&lt;script&gt;&amp;') && !live.includes('<script>'), 'live code escaped');
  ok(live.includes('md-code-copy') && live.includes('>TS<'), 'live label and copy button');
  ok(!live.includes('hljs-keyword'), 'open block is plain');
  ok(renderMarkdown(open).includes('hljs-keyword'), 'unclosed final block highlighted');
  ok(renderMarkdown(open, true) === live, 'final cache isolated from live output');
  const prose = '**Hello** [link](https://example.org)\n\n<div>raw</div>';
  ok(renderMarkdown(prose, true) === renderMarkdown(prose), 'prose unchanged');
}

{
  const open = '  ~~~~ts\nconst answer = 42;\n';
  for (const tail of ['~~~', '````', '~~~~more']) {
    ok(!renderMarkdown(open + tail, true).includes('hljs-keyword'), `not closed by ${tail}`);
  }
  const closed = open + '  ~~~~~ \n';
  ok(renderMarkdown(closed, true).includes('hljs-keyword'), 'longer closing fence supported');
  ok(renderMarkdown(closed, true) === renderMarkdown(closed), 'closed fence matches final HTML');
}

// Each closed block is highlighted once even as the following block grows.
{
  let calls = 0;
  const counter = { 'before:highlight': () => { calls++; } };
  hljs.addPlugin(counter);
  try {
    const first = '```ts\nconst first = 1;\n```';
    const second = '\n\n```ts\nconst second = 2;';
    for (let i = 1; i <= second.length; i++) renderMarkdown(first + second.slice(0, i), true);
    ok(calls === 1, 'completed block reused, partial block deferred');
    const closed = first + second + '\n```';
    const html = renderMarkdown(closed, true);
    ok(calls === 2, 'second block highlighted on closure');
    ok(html === renderMarkdown(closed), 'multiple blocks match final HTML');
  } finally {
    hljs.removePlugin(counter);
  }
}

console.log('markdown tests passed');
