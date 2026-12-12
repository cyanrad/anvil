import {
  applyMarkdownImageWidth,
  extractAllWikiTargets,
  findPageByWikiTarget,
  parseImageAltSpec,
  parseMarkdownImagesInLine,
  parseWikiLinksInLine,
  quickSwitchPages,
  resolveKnowledgeAssetUrl,
  slugifyPageTitle,
} from './wikiLinks.ts';

const eq = <T>(actual: T, expected: T, label: string): void => {
  const a = JSON.stringify(actual);
  const b = JSON.stringify(expected);
  if (a !== b) {
    throw new Error(`${label}: expected ${b}, got ${a}`);
  }
};

// slugifyPageTitle
eq(slugifyPageTitle('Auth Flow'), 'auth-flow', 'slugify spaces');
eq(slugifyPageTitle('  API / v2 Design!! '), 'api-v2-design', 'slugify punctuation');
eq(slugifyPageTitle('---'), 'page', 'slugify fallback');

// parseWikiLinksInLine
{
  const links = parseWikiLinksInLine(
    'See [[Architecture]], [[Auth Flow|Login]], [[DB Schema#Migrations|DB]], and `[[Ignored]]`',
  );
  eq(links.length, 3, 'wikilink count ignores inline code');
  eq(links[0].target, 'Architecture', 'plain link target');
  eq(links[0].display, 'Architecture', 'plain link display');
  eq(links[1].target, 'Auth Flow', 'aliased link target');
  eq(links[1].display, 'Login', 'aliased link display');
  eq(links[2].target, 'DB Schema', 'heading link target');
  eq(links[2].heading, 'Migrations', 'heading link anchor');
  eq(links[2].display, 'DB', 'heading+alias display');
}

// escaped wikilink ignored
eq(parseWikiLinksInLine('Use \\[[Not a link]] literally').length, 0, 'escaped wikilink ignored');

// parseMarkdownImagesInLine + Obsidian resize width helpers
{
  const imgs = parseMarkdownImagesInLine(
    'Diagram: ![System Map|420](assets/img-1.png) ![|280](assets/img-2.png) and `![code](assets/x.png)`',
  );
  eq(imgs.length, 2, 'image count ignores inline code');
  eq(imgs[0].alt, 'System Map', 'image alt stripped of width');
  eq(imgs[0].src, 'assets/img-1.png', 'image src');
  eq(imgs[0].width, 420, 'image width parsed from alt|width');
  eq(imgs[1].alt, '', 'empty alt with |width');
  eq(imgs[1].width, 280, 'width parsed from |width');

  eq(parseImageAltSpec('360'), { alt: '', width: 360 }, 'bare numeric alt treated as width');
  eq(parseImageAltSpec('Diagram|400x300'), { alt: 'Diagram', width: 400 }, 'WxH width extracted');
  eq(
    applyMarkdownImageWidth('![System Map](assets/img-1.png)', 500),
    '![System Map|500](assets/img-1.png)',
    'adds width to image token',
  );
  eq(
    applyMarkdownImageWidth('![System Map|500](assets/img-1.png)', 320),
    '![System Map|320](assets/img-1.png)',
    'updates existing width in image token',
  );
  eq(
    applyMarkdownImageWidth('![System Map|320](assets/img-1.png)', null),
    '![System Map](assets/img-1.png)',
    'clears width from image token',
  );
  eq(
    applyMarkdownImageWidth('![](assets/img-1.png "cap")', 240),
    '![|240](assets/img-1.png "cap")',
    'preserves empty alt and title suffix',
  );
}

// resolveKnowledgeAssetUrl
eq(
  resolveKnowledgeAssetUrl('proj-123', 'assets/shot.png'),
  '/kb-assets/proj-123/shot.png',
  'resolves relative asset path',
);
eq(
  resolveKnowledgeAssetUrl('proj-123', './assets/shot.png'),
  '/kb-assets/proj-123/shot.png',
  'resolves dot-slash asset path',
);
eq(
  resolveKnowledgeAssetUrl('proj-123', 'https://example.com/a.png'),
  'https://example.com/a.png',
  'keeps remote https url',
);

// extractAllWikiTargets + findPageByWikiTarget
{
  const targets = extractAllWikiTargets('Link [[Auth Flow]] and [[auth-flow|again]] plus [[Deploy]]');
  eq(targets, ['Auth Flow', 'Deploy'], 'deduplicates by slug');

  const pages = [
    { id: '1', slug: 'overview', title: 'Overview' },
    { id: '2', slug: 'auth-flow', title: 'Auth Flow' },
  ];
  eq(findPageByWikiTarget(pages, 'auth flow')?.id, '2', 'case-insensitive lookup');
  eq(findPageByWikiTarget(pages, 'auth-flow')?.id, '2', 'slug lookup');
  eq(findPageByWikiTarget(pages, 'Missing')?.id, undefined, 'missing lookup');
}

// quickSwitchPages
{
  const all = [
    { id: '1', slug: 'cardivore', title: 'Cardivore' },
    { id: '2', slug: 'architecture', title: 'Architecture' },
    { id: '3', slug: 'auth-flow', title: 'Auth Flow' },
    { id: '4', slug: 'database', title: 'Database' },
    { id: '5', slug: 'deployment', title: 'Deployment' },
    { id: '6', slug: 'testing', title: 'Testing' },
  ];

  // Empty query returns last 5 visited in recency order, ignoring deleted IDs.
  eq(
    quickSwitchPages(all, ['6', 'deleted', '5', '4', '3', '2', '1'], '').map((p) => p.id),
    ['6', '5', '4', '3', '2'],
    'empty query returns last 5 visited pages',
  );

  // Typing searches titles globally regardless of recent history.
  eq(
    quickSwitchPages(all, ['6'], 'card').map((p) => p.id),
    ['1'],
    'prefix title match finds non-recent page',
  );
  eq(
    quickSwitchPages(all, [], 'flow').map((p) => p.id),
    ['3'],
    'substring title match',
  );
  eq(
    quickSwitchPages(all, [], 'af').map((p) => p.id),
    ['3'],
    'subsequence title match',
  );
}

console.log('wikiLinks tests passed');
