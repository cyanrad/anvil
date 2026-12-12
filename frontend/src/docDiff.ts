export interface InlineDiffSegment {
  text: string;
  changed: boolean;
}

export interface DiffRow {
  kind: 'context' | 'add' | 'remove';
  oldLine: number | null;
  newLine: number | null;
  text: string;
  segments?: InlineDiffSegment[];
}

export interface DiffHunk {
  header: string;
  oldStart: number;
  oldCount: number;
  newStart: number;
  newCount: number;
  lines: DiffRow[];
}

export interface UnifiedDiffResult {
  linesAdded: number;
  linesRemoved: number;
  allRows: DiffRow[];
  hunks: DiffHunk[];
}

const MAX_LCS_CELLS = 1_500_000;

const splitLines = (text: string): string[] => {
  if (!text) return [];
  const normalized = text.replace(/\r\n/g, '\n');
  const lines = normalized.split('\n');
  if (lines.length > 0 && lines[lines.length - 1] === '') {
    lines.pop();
  }
  return lines;
};

const tokenizeInline = (line: string): string[] => {
  const matches = line.match(/\s+|[^\s\w]+|\w+/g);
  return matches ?? (line ? [line] : []);
};

/** Computes word/token-level inline highlights for a paired removed + added line. */
const computeInlineSegments = (
  oldText: string,
  newText: string,
): { oldSegs: InlineDiffSegment[]; newSegs: InlineDiffSegment[] } => {
  const a = tokenizeInline(oldText);
  const b = tokenizeInline(newText);
  if (a.length === 0 && b.length === 0) {
    return { oldSegs: [], newSegs: [] };
  }
  if (a.length * b.length > 80_000) {
    return {
      oldSegs: oldText ? [{ text: oldText, changed: true }] : [],
      newSegs: newText ? [{ text: newText, changed: true }] : [],
    };
  }

  let prefix = 0;
  while (prefix < a.length && prefix < b.length && a[prefix] === b[prefix]) {
    prefix += 1;
  }
  let suffix = 0;
  while (
    suffix < a.length - prefix &&
    suffix < b.length - prefix &&
    a[a.length - 1 - suffix] === b[b.length - 1 - suffix]
  ) {
    suffix += 1;
  }

  const midA = a.slice(prefix, a.length - suffix);
  const midB = b.slice(prefix, b.length - suffix);

  const m = midA.length;
  const n = midB.length;
  const dp = new Int32Array((m + 1) * (n + 1));
  const width = n + 1;
  for (let i = m - 1; i >= 0; i -= 1) {
    for (let j = n - 1; j >= 0; j -= 1) {
      if (midA[i] === midB[j]) {
        dp[i * width + j] = dp[(i + 1) * width + (j + 1)] + 1;
      } else {
        const down = dp[(i + 1) * width + j];
        const right = dp[i * width + (j + 1)];
        dp[i * width + j] = down >= right ? down : right;
      }
    }
  }

  const oldRaw: InlineDiffSegment[] = [];
  const newRaw: InlineDiffSegment[] = [];

  const pushSeg = (target: InlineDiffSegment[], text: string, changed: boolean): void => {
    if (!text) return;
    const prev = target[target.length - 1];
    if (prev && prev.changed === changed) {
      prev.text += text;
    } else {
      target.push({ text, changed });
    }
  };

  for (let k = 0; k < prefix; k += 1) {
    pushSeg(oldRaw, a[k], false);
    pushSeg(newRaw, b[k], false);
  }

  let i = 0;
  let j = 0;
  while (i < m && j < n) {
    if (midA[i] === midB[j]) {
      pushSeg(oldRaw, midA[i], false);
      pushSeg(newRaw, midB[j], false);
      i += 1;
      j += 1;
    } else if (dp[(i + 1) * width + j] >= dp[i * width + (j + 1)]) {
      pushSeg(oldRaw, midA[i], true);
      i += 1;
    } else {
      pushSeg(newRaw, midB[j], true);
      j += 1;
    }
  }
  while (i < m) {
    pushSeg(oldRaw, midA[i], true);
    i += 1;
  }
  while (j < n) {
    pushSeg(newRaw, midB[j], true);
    j += 1;
  }

  for (let k = 0; k < suffix; k += 1) {
    pushSeg(oldRaw, a[a.length - suffix + k], false);
    pushSeg(newRaw, b[b.length - suffix + k], false);
  }

  return { oldSegs: oldRaw, newSegs: newRaw };
};

const annotateInlineHighlights = (rows: DiffRow[]): void => {
  let idx = 0;
  while (idx < rows.length) {
    if (rows[idx].kind !== 'remove') {
      idx += 1;
      continue;
    }
    const remStart = idx;
    while (idx < rows.length && rows[idx].kind === 'remove') {
      idx += 1;
    }
    const addStart = idx;
    while (idx < rows.length && rows[idx].kind === 'add') {
      idx += 1;
    }
    const remCount = addStart - remStart;
    const addCount = idx - addStart;
    const pairCount = Math.min(remCount, addCount);
    for (let p = 0; p < pairCount; p += 1) {
      const rRow = rows[remStart + p];
      const aRow = rows[addStart + p];
      const { oldSegs, newSegs } = computeInlineSegments(rRow.text, aRow.text);
      rRow.segments = oldSegs;
      aRow.segments = newSegs;
    }
  }
};

/**
 * Computes a git-style unified diff with 3 lines of context per hunk, line numbers,
 * and inline word-level change highlights on modified line pairs.
 */
export const computeUnifiedDiff = (
  beforeText: string,
  afterText: string,
  contextLines = 3,
): UnifiedDiffResult => {
  const a = splitLines(beforeText);
  const b = splitLines(afterText);

  let prefix = 0;
  while (prefix < a.length && prefix < b.length && a[prefix] === b[prefix]) {
    prefix += 1;
  }
  let suffix = 0;
  while (
    suffix < a.length - prefix &&
    suffix < b.length - prefix &&
    a[a.length - 1 - suffix] === b[b.length - 1 - suffix]
  ) {
    suffix += 1;
  }

  const allRows: DiffRow[] = [];
  let oldNum = 1;
  let newNum = 1;

  for (let k = 0; k < prefix; k += 1) {
    allRows.push({ kind: 'context', oldLine: oldNum++, newLine: newNum++, text: a[k] });
  }

  const midA = a.slice(prefix, a.length - suffix);
  const midB = b.slice(prefix, b.length - suffix);
  const m = midA.length;
  const n = midB.length;

  let linesAdded = 0;
  let linesRemoved = 0;

  if (m === 0) {
    for (const line of midB) {
      allRows.push({ kind: 'add', oldLine: null, newLine: newNum++, text: line });
      linesAdded += 1;
    }
  } else if (n === 0) {
    for (const line of midA) {
      allRows.push({ kind: 'remove', oldLine: oldNum++, newLine: null, text: line });
      linesRemoved += 1;
    }
  } else if (m * n > MAX_LCS_CELLS) {
    // Graceful linear fallback for very large files.
    for (const line of midA) {
      allRows.push({ kind: 'remove', oldLine: oldNum++, newLine: null, text: line });
      linesRemoved += 1;
    }
    for (const line of midB) {
      allRows.push({ kind: 'add', oldLine: null, newLine: newNum++, text: line });
      linesAdded += 1;
    }
  } else {
    const width = n + 1;
    const dp = new Int32Array((m + 1) * width);
    for (let i = m - 1; i >= 0; i -= 1) {
      const rowOffset = i * width;
      const nextRowOffset = (i + 1) * width;
      const ai = midA[i];
      for (let j = n - 1; j >= 0; j -= 1) {
        if (ai === midB[j]) {
          dp[rowOffset + j] = dp[nextRowOffset + j + 1] + 1;
        } else {
          const down = dp[nextRowOffset + j];
          const right = dp[rowOffset + j + 1];
          dp[rowOffset + j] = down >= right ? down : right;
        }
      }
    }

    let i = 0;
    let j = 0;
    while (i < m && j < n) {
      if (midA[i] === midB[j]) {
        allRows.push({ kind: 'context', oldLine: oldNum++, newLine: newNum++, text: midA[i] });
        i += 1;
        j += 1;
      } else if (dp[(i + 1) * width + j] >= dp[i * width + (j + 1)]) {
        allRows.push({ kind: 'remove', oldLine: oldNum++, newLine: null, text: midA[i] });
        linesRemoved += 1;
        i += 1;
      } else {
        allRows.push({ kind: 'add', oldLine: null, newLine: newNum++, text: midB[j] });
        linesAdded += 1;
        j += 1;
      }
    }
    while (i < m) {
      allRows.push({ kind: 'remove', oldLine: oldNum++, newLine: null, text: midA[i] });
      linesRemoved += 1;
      i += 1;
    }
    while (j < n) {
      allRows.push({ kind: 'add', oldLine: null, newLine: newNum++, text: midB[j] });
      linesAdded += 1;
      j += 1;
    }
  }

  for (let k = 0; k < suffix; k += 1) {
    allRows.push({
      kind: 'context',
      oldLine: oldNum++,
      newLine: newNum++,
      text: a[a.length - suffix + k],
    });
  }

  annotateInlineHighlights(allRows);

  // Build git-style hunks around changed rows.
  const changedIndices: number[] = [];
  for (let idx = 0; idx < allRows.length; idx += 1) {
    if (allRows[idx].kind !== 'context') {
      changedIndices.push(idx);
    }
  }

  const hunks: DiffHunk[] = [];
  if (changedIndices.length > 0) {
    const ctx = Math.max(0, contextLines);
    const ranges: Array<{ start: number; end: number }> = [];
    for (const ci of changedIndices) {
      const start = Math.max(0, ci - ctx);
      const end = Math.min(allRows.length - 1, ci + ctx);
      const prev = ranges[ranges.length - 1];
      if (prev && start <= prev.end + 1) {
        prev.end = Math.max(prev.end, end);
      } else {
        ranges.push({ start, end });
      }
    }

    for (const r of ranges) {
      const slice = allRows.slice(r.start, r.end + 1);
      let oldStart = 0;
      let oldCount = 0;
      let newStart = 0;
      let newCount = 0;
      for (const row of slice) {
        if (row.oldLine !== null) {
          if (oldStart === 0) oldStart = row.oldLine;
          oldCount += 1;
        }
        if (row.newLine !== null) {
          if (newStart === 0) newStart = row.newLine;
          newCount += 1;
        }
      }
      const header = `@@ -${oldStart},${oldCount} +${newStart},${newCount} @@`;
      hunks.push({ header, oldStart, oldCount, newStart, newCount, lines: slice });
    }
  }

  return { linesAdded, linesRemoved, allRows, hunks };
};
