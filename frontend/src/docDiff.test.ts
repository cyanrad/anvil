import { computeUnifiedDiff } from './docDiff.ts';

const eq = (actual: unknown, expected: unknown, label: string): void => {
  const a = JSON.stringify(actual);
  const e = JSON.stringify(expected);
  if (a !== e) throw new Error(`${label}: expected ${e}, got ${a}`);
};

// 1. Created page (empty before) produces a single all-added hunk.
{
  const diff = computeUnifiedDiff('', '# Intro\nHello world\n');
  eq(diff.linesAdded, 2, '2 added lines');
  eq(diff.linesRemoved, 0, '0 removed lines');
  eq(diff.hunks.length, 1, 'single hunk');
  eq(diff.hunks[0].header, '@@ -0,0 +1,2 @@', 'git hunk header for new file');
}

// 2. Deleted page (empty after) produces a single all-removed hunk.
{
  const diff = computeUnifiedDiff('Line A\nLine B\n', '');
  eq(diff.linesAdded, 0, '0 added lines');
  eq(diff.linesRemoved, 2, '2 removed lines');
  eq(diff.hunks.length, 1, 'single hunk');
  eq(diff.hunks[0].header, '@@ -1,2 +0,0 @@', 'git hunk header for deleted file');
}

// 3. Long unchanged region splits into two separate hunks with 3 lines of context and inline word highlights.
{
  const before = [
    'L1', 'L2', 'L3', 'L4', 'L5',
    'L6', 'L7', 'L8', 'L9', 'L10',
    'L11', 'L12', 'L13', 'L14', 'L15',
  ].join('\n');
  const after = [
    'L1', 'L2 updated', 'L3', 'L4', 'L5',
    'L6', 'L7', 'L8', 'L9', 'L10',
    'L11', 'L12', 'L13', 'L14', 'L15', 'L16 added',
  ].join('\n');

  const diff = computeUnifiedDiff(before, after, 3);
  eq(diff.linesAdded, 2, '2 added lines');
  eq(diff.linesRemoved, 1, '1 removed line');
  eq(diff.hunks.length, 2, 'splits into 2 separate hunks');

  // Verify inline word highlight on modified L2 -> L2 updated.
  const addedRow = diff.hunks[0].lines.find((l) => l.kind === 'add');
  eq(
    addedRow?.segments,
    [
      { text: 'L2', changed: false },
      { text: ' updated', changed: true },
    ],
    'inline highlights mark only changed tokens',
  );
}

// 4. Identical content produces 0 hunks.
{
  const diff = computeUnifiedDiff('same\nlines\n', 'same\nlines\n');
  eq(diff.linesAdded, 0, 'no added lines');
  eq(diff.linesRemoved, 0, 'no removed lines');
  eq(diff.hunks.length, 0, 'no hunks for identical text');
}

console.log('docDiff tests passed');
