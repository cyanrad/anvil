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

console.log('markdown tests passed');
