import hljs, { type Mode } from 'highlight.js';

// Git-only grammars: leave existing aliases (especially ts/tsx) and auto-detection alone.
hljs.registerLanguage('svelte-script', () => {
  const ts = hljs.getLanguage('typescript')!.rawDefinition!();
  ts.contains.unshift({
    scope: 'built_in',
    match: /\$(?:state|derived|effect|props|bindable|inspect|host)\b/,
  });
  return { ...ts, aliases: [], disableAutodetect: true };
});

const embedded = (begin: RegExp, end: RegExp, subLanguage: string): Mode => ({
  begin, end, subLanguage, excludeBegin: true, excludeEnd: true,
});

// Let the embedded language consume nested object literals and quoted braces
// instead of treating their first `}` as the end of a template expression.
const expression = (begin: RegExp, end: RegExp, subLanguage: string): Mode => {
  const quoted = [/'(?:\\.|[^'\\])*'/, /"(?:\\.|[^"\\])*"/, /`(?:\\.|[^`\\])*`/]
    .map((match) => ({ match, skip: true }));
  return {
    scope: 'template-variable', begin, end, subLanguage,
    beginScope: 'keyword', endScope: 'punctuation',
    contains: [...quoted, { begin: /\{/, end: /\}/, skip: true, contains: [...quoted, 'self'] }],
  };
};

for (const name of ['svelte', 'vue', 'astro', 'git-jsx']) {
  hljs.registerLanguage(name, () => {
    const script = name === 'svelte' ? 'svelte-script' : 'typescript';
    const contains: Mode[] = [
      hljs.COMMENT(/<!--/, /-->/),
      embedded(/<script\b[^>]*>/i, /<\/script\s*>/i, script),
      embedded(/<style\b[^>]*\blang\s*=\s*['"]?less\b[^>]*>/i, /<\/style\s*>/i, 'less'),
      embedded(/<style\b[^>]*>/i, /<\/style\s*>/i, 'scss'),
      name === 'vue'
        ? expression(/\{\{/, /\}\}/, script)
        : expression(/\{(?:[#:@/]\w+)?/, /\}/, script),
    ];
    if (name === 'astro') contains.unshift(embedded(/^---[ \t]*$/, /^---[ \t]*$/, script));
    return { disableAutodetect: true, subLanguage: 'xml', contains };
  });
}

hljs.registerLanguage('ejs', () => ({
  disableAutodetect: true, subLanguage: 'xml',
  contains: [hljs.COMMENT(/<%#/, /%>/), embedded(/<%[=_-]?/, /[-_]?%>/, 'javascript')],
}));
hljs.registerLanguage('blade', () => ({
  disableAutodetect: true, subLanguage: 'xml',
  contains: [
    hljs.COMMENT(/\{\{--/, /--\}\}/), expression(/\{\{/, /\}\}/, 'php'),
    expression(/\{!!/, /!!\}/, 'php'), { scope: 'keyword', match: /@\w+/ },
    embedded(/<\?php/, /\?>/, 'php'),
  ],
}));
hljs.registerLanguage('razor', () => ({
  disableAutodetect: true, subLanguage: 'xml',
  contains: [hljs.COMMENT(/@\*/, /\*@/), expression(/@(?:code\s*)?\{/, /\}/, 'csharp'),
    { scope: 'template-variable', match: /@[\w.]+/ }],
}));

// Small token sets for common schema/infra files without bundled grammars.
for (const name of ['hcl', 'prisma']) {
  hljs.registerLanguage(name, () => ({
    disableAutodetect: true,
    keywords: {
      keyword: name === 'hcl'
        ? 'terraform provider resource data module variable output locals dynamic for in if'
        : 'model enum type generator datasource view',
      type: name === 'hcl' ? 'string number bool list map set object tuple' : 'String Boolean Int BigInt Float Decimal DateTime Json Bytes',
      literal: 'true false null',
    },
    contains: [
      hljs.C_LINE_COMMENT_MODE, hljs.C_BLOCK_COMMENT_MODE, hljs.HASH_COMMENT_MODE,
      hljs.QUOTE_STRING_MODE, hljs.NUMBER_MODE, { scope: 'meta', match: /@@?[\w.]+/ },
      { scope: 'attr', match: /\b[\w-]+(?=\s*=)/ },
    ],
  }));
}

const render = (code: string, language: string): string =>
  hljs.highlight(code, { language, ignoreIllegals: true }).value;

// Unified diffs often start inside a component block. Use explicit boundaries
// first, then local syntax, without needing a checkout or a full-file request.
export const highlightSource = (code: string, language: string, path: string): string => {
  if (/\.[jt]sx$/i.test(path) && /^\s*<(?:\/?[a-z]|>)/i.test(code)) return render(code, 'git-jsx');
  if (language === 'xml' && /\.html?$/i.test(path) && code.includes('{{')) return render(code, 'vue');
  if (language !== 'svelte' && language !== 'vue' && language !== 'astro') return render(code, language);

  const script = language === 'svelte' ? 'svelte-script' : 'typescript';
  const boundary = /<(\/?)(script|style)\b/i.exec(code);
  if (boundary?.[1]) {
    const first = boundary[2].toLowerCase() === 'style' ? 'scss' : script;
    return render(code.slice(0, boundary.index), first) + render(code.slice(boundary.index), language);
  }
  if (boundary || /^\s*(?:<|---|\{[#:@/]|\{\{)/.test(code)) return render(code, language);
  if (/^[ \t]*[@:\w-]+=\{/m.test(code)) return render(code, language);
  if (/^[ \t]*(?:import|export|const|let|var|function|interface|type|return|async|if|await|class)\b(?![:=])/m.test(code)) {
    return render(code, script);
  }
  const selector = /^[ \t]*(?:[.#&:][^{\n]*|[a-z][\w-]*(?:[:.#][^{\n]*)?[ \t]*)\{/m;
  const declaration = /^[ \t]*(?:[-a-z][\w-]*[ \t]*:[^;\n]+;|@(?:media|supports|keyframes)\b)/m;
  if (selector.test(code) || declaration.test(code)) {
    return render(code, 'scss');
  }
  if (/<\/?[a-z]|\{[#:@/{\w$]/i.test(code)) return render(code, language);
  return render(code, script);
};
