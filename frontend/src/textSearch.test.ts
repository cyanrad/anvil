import {
  extractSelectionQuery,
  findNearestMatchIndex,
  findTextMatches,
  mapMatchToSegments,
  stepMatchIndex,
  type TextSegment,
} from './textSearch.ts';

const eq = (actual: unknown, expected: unknown, label: string): void => {
  const a = JSON.stringify(actual);
  const b = JSON.stringify(expected);
  if (a !== b) {
    throw new Error(`${label}: expected ${b}, got ${a}`);
  }
};

// 1) Case-insensitive and case-sensitive non-overlapping matches.
{
  const matches = findTextMatches('Cardivore card CARDIVORE', 'card');
  eq(
    matches,
    [
      { from: 0, to: 4 },
      { from: 10, to: 14 },
      { from: 15, to: 19 },
    ],
    'case-insensitive matches',
  );

  const sensitive = findTextMatches('Cardivore card CARDIVORE', 'card', true);
  eq(sensitive, [{ from: 10, to: 14 }], 'case-sensitive matches');

  // Non-overlapping semantics ("aaaa" with "aa" -> 2 matches, not 3).
  eq(
    findTextMatches('aaaa', 'aa'),
    [
      { from: 0, to: 2 },
      { from: 2, to: 4 },
    ],
    'non-overlapping matches',
  );

  eq(findTextMatches('hello', ''), [], 'empty query');
  eq(findTextMatches('', 'hello'), [], 'empty source');
}

// 2) Match index stepping with wrap-around.
{
  eq(stepMatchIndex(0, 0, 1), -1, 'step empty');
  eq(stepMatchIndex(-1, 3, 1), 0, 'step from -1 next');
  eq(stepMatchIndex(-1, 3, -1), 2, 'step from -1 prev');
  eq(stepMatchIndex(0, 3, 1), 1, 'step next');
  eq(stepMatchIndex(2, 3, 1), 0, 'step wrap next');
  eq(stepMatchIndex(0, 3, -1), 2, 'step wrap prev');
  eq(stepMatchIndex(1, 3, -1), 0, 'step prev');
}

// 3) Nearest match selection from cursor offset.
{
  const matches = findTextMatches('alpha beta alpha gamma alpha', 'alpha');
  eq(findNearestMatchIndex(matches, 0), 0, 'cursor at 0');
  eq(findNearestMatchIndex(matches, 1), 1, 'cursor at 1');
  eq(findNearestMatchIndex(matches, 11), 1, 'cursor at 11');
  eq(findNearestMatchIndex(matches, 12), 2, 'cursor at 12');
  eq(findNearestMatchIndex(matches, 25), 0, 'cursor wraps to 0');
  eq(findNearestMatchIndex([], 5), -1, 'empty nearest');
}

// 4) Mapping concatenated offsets across multiple syntax-highlight/inline segments.
{
  const segments: TextSegment<string>[] = [
    { item: 'n1', start: 0, end: 5 },   // "const"
    { item: 'n2', start: 5, end: 6 },   // " "
    { item: 'n3', start: 6, end: 9 },   // "foo"
    { item: 'n4', start: 9, end: 14 },  // " = 42"
  ];
  // Match spanning n1 -> n3 ("const foo")
  eq(
    mapMatchToSegments(segments, 0, 9),
    {
      startItem: 'n1',
      startOffset: 0,
      endItem: 'n3',
      endOffset: 3,
    },
    'cross-segment span',
  );

  // Match inside a single segment ("= 42")
  eq(
    mapMatchToSegments(segments, 10, 14),
    {
      startItem: 'n4',
      startOffset: 1,
      endItem: 'n4',
      endOffset: 5,
    },
    'single-segment span',
  );

  eq(mapMatchToSegments(segments, 14, 15), null, 'out of bounds span');
  eq(mapMatchToSegments([], 0, 1), null, 'empty segments');
}

// 5) Selection pre-fill sanitization.
{
  eq(extractSelectionQuery('  hello world  '), 'hello world', 'trimmed selection');
  eq(extractSelectionQuery('line1\nline2'), '', 'reject multiline');
  eq(extractSelectionQuery('   '), '', 'reject whitespace');
  eq(extractSelectionQuery('a'.repeat(121)), '', 'reject overly long');
}

console.log('textSearch tests passed');
