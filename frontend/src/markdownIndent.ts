export const LIST_INDENT = '    ';
export const LIST_INDENT_WIDTH = 4;

export interface DocLineInfo {
  number: number;
  from: number;
  text: string;
}

export interface SelectionRangeLike {
  from: number;
  to: number;
}

export interface TextChangeSpec {
  from: number;
  to: number;
  insert: string;
}

/** Computes visual nesting depth from leading spaces/tabs (4 columns per indent level). */
export const indentLevelForLeading = (leading: string): number => {
  let cols = 0;
  for (let i = 0; i < leading.length; i++) {
    cols += leading[i] === '\t' ? LIST_INDENT_WIDTH : 1;
  }
  return Math.floor(cols / LIST_INDENT_WIDTH);
};

/**
 * Returns the unique line numbers touched by the given selection ranges.
 * Mirrors standard editor behavior: a multi-line selection ending right at column 0
 * of the next line does not include that trailing line.
 */
export const selectedLineNumbers = (
  lineAtPos: (pos: number) => DocLineInfo,
  ranges: readonly SelectionRangeLike[],
): number[] => {
  const seen = new Set<number>();
  const ordered: number[] = [];
  for (const r of ranges) {
    const startLine = lineAtPos(r.from);
    let endLine = lineAtPos(r.to);
    if (r.to > r.from && r.to === endLine.from && endLine.number > startLine.number) {
      endLine = lineAtPos(r.to - 1);
    }
    for (let ln = startLine.number; ln <= endLine.number; ln++) {
      if (!seen.has(ln)) {
        seen.add(ln);
        ordered.push(ln);
      }
    }
  }
  return ordered.sort((a, b) => a - b);
};

/**
 * Computes line-prefix changes to indent (add 4 spaces) or outdent (remove up to 4 spaces / 1 tab)
 * every line covered by the current cursor or selection.
 */
export const computeLineIndentChanges = (
  lineByNumber: (n: number) => DocLineInfo,
  lineAtPos: (pos: number) => DocLineInfo,
  ranges: readonly SelectionRangeLike[],
  direction: 'indent' | 'outdent',
): TextChangeSpec[] => {
  const lineNums = selectedLineNumbers(lineAtPos, ranges);
  const changes: TextChangeSpec[] = [];

  for (const ln of lineNums) {
    const line = lineByNumber(ln);
    if (direction === 'indent') {
      changes.push({ from: line.from, to: line.from, insert: LIST_INDENT });
      continue;
    }

    // Outdent: remove 1 leading tab or up to 4 leading spaces.
    if (line.text.startsWith('\t')) {
      changes.push({ from: line.from, to: line.from + 1, insert: '' });
      continue;
    }
    let removeCount = 0;
    while (removeCount < LIST_INDENT_WIDTH && line.text[removeCount] === ' ') {
      removeCount++;
    }
    if (removeCount > 0) {
      changes.push({ from: line.from, to: line.from + removeCount, insert: '' });
    }
  }

  return changes;
};
