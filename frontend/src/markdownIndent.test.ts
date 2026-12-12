import {
  computeLineIndentChanges,
  indentLevelForLeading,
  LIST_INDENT,
  type DocLineInfo,
  type SelectionRangeLike,
} from './markdownIndent.ts';

const eq = (actual: unknown, expected: unknown, label: string): void => {
  const a = JSON.stringify(actual);
  const e = JSON.stringify(expected);
  if (a !== e) throw new Error(`${label}: expected ${e}, got ${a}`);
};

const applyToDoc = (
  doc: string,
  ranges: SelectionRangeLike[],
  direction: 'indent' | 'outdent',
): string => {
  const rawLines = doc.split('\n');
  const infos: DocLineInfo[] = [];
  let offset = 0;
  for (let i = 0; i < rawLines.length; i++) {
    infos.push({ number: i + 1, from: offset, text: rawLines[i] });
    offset += rawLines[i].length + 1;
  }
  const lineByNumber = (n: number): DocLineInfo => infos[n - 1];
  const lineAtPos = (pos: number): DocLineInfo => {
    for (let i = infos.length - 1; i >= 0; i--) {
      if (pos >= infos[i].from) return infos[i];
    }
    return infos[0];
  };

  const changes = computeLineIndentChanges(lineByNumber, lineAtPos, ranges, direction);
  let out = doc;
  // Apply from back to front so earlier offsets stay valid.
  for (let i = changes.length - 1; i >= 0; i--) {
    const c = changes[i];
    out = out.slice(0, c.from) + c.insert + out.slice(c.to);
  }
  return out;
};

// 1. Single cursor anywhere on a bullet point adds 4 spaces before the bullet.
{
  const doc = '- Parent\n- Child';
  const cursorInChild = doc.indexOf('Child') + 2;
  const indented = applyToDoc(doc, [{ from: cursorInChild, to: cursorInChild }], 'indent');
  eq(indented, '- Parent\n    - Child', 'single bullet indent adds 4 spaces');

  // Pressing Tab again nests one level deeper (8 spaces).
  const cursor2 = indented.indexOf('Child');
  const deeper = applyToDoc(indented, [{ from: cursor2, to: cursor2 }], 'indent');
  eq(deeper, '- Parent\n        - Child', 'double indent adds 8 spaces');

  // Shift-Tab removes 4 spaces cleanly.
  const outdented = applyToDoc(deeper, [{ from: deeper.indexOf('Child'), to: deeper.indexOf('Child') }], 'outdent');
  eq(outdented, '- Parent\n    - Child', 'outdent removes 4 spaces');
}

// 2. Selecting multiple bullet points indents every selected bullet by 4 spaces.
{
  const doc = '- Root\n- One\n- Two\n- Three\n- Untouched';
  const from = doc.indexOf('- One') + 2;
  const to = doc.indexOf('- Three') + 4;
  const indented = applyToDoc(doc, [{ from, to }], 'indent');
  eq(
    indented,
    `- Root\n${LIST_INDENT}- One\n${LIST_INDENT}- Two\n${LIST_INDENT}- Three\n- Untouched`,
    'multi-bullet selection indents all selected lines',
  );

  // Selection ending right at column 0 of the next line excludes that trailing line.
  const lineEndExclusive = applyToDoc(
    doc,
    [{ from: doc.indexOf('- One'), to: doc.indexOf('- Three') }],
    'indent',
  );
  eq(
    lineEndExclusive,
    '- Root\n    - One\n    - Two\n- Three\n- Untouched',
    'selection ending at column 0 does not indent trailing line',
  );

  // Outdent handles mixed indentation (4 spaces, 2 spaces, 0 spaces, tab).
  const mixed = '    - Four\n  - Two\n- Zero\n\t- Tab';
  const out = applyToDoc(mixed, [{ from: 0, to: mixed.length }], 'outdent');
  eq(out, '- Four\n- Two\n- Zero\n- Tab', 'mixed outdent removes up to 4 spaces or 1 tab');
}

// 3. Nesting level calculation.
{
  eq(indentLevelForLeading(''), 0, 'level 0');
  eq(indentLevelForLeading('  '), 0, '2 spaces still level 0');
  eq(indentLevelForLeading('    '), 1, '4 spaces is level 1');
  eq(indentLevelForLeading('        '), 2, '8 spaces is level 2');
  eq(indentLevelForLeading('\t'), 1, 'tab is level 1');
}

console.log('markdownIndent tests passed');
