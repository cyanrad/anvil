import { extractAssistantCopyText, extractTicketIdsFromText } from './chatActions.ts';

const eq = (actual: unknown, expected: unknown, label: string): void => {
  const a = JSON.stringify(actual);
  const e = JSON.stringify(expected);
  if (a !== e) throw new Error(`${label}: expected ${e}, got ${a}`);
};

// 1. Assistant output extraction joins text parts and ignores thinking/tool/checklist blocks.
{
  const output = extractAssistantCopyText({
    text: 'ignored fallback',
    parts: [
      { id: 'th-1', kind: 'thinking', text: 'internal reasoning' },
      {
        id: 'tool-1',
        kind: 'tool',
        tool: { stepIndex: 1, name: 'Read', summary: 'a.ts', output: 'raw', status: 'done' },
      },
      { id: 'txt-1', kind: 'text', text: 'First paragraph.\n' },
      { id: 'txt-2', kind: 'text', text: '   ' },
      { id: 'txt-3', kind: 'text', text: 'Second paragraph with `code`.' },
    ],
  });
  eq(output, 'First paragraph.\n\nSecond paragraph with `code`.', 'joins non-empty text parts');

  eq(
    extractAssistantCopyText({ text: '  Plain fallback reply  ', parts: [] }),
    'Plain fallback reply',
    'falls back to msg.text when parts empty',
  );

  eq(
    extractAssistantCopyText({
      text: '',
      parts: [{ id: 'th-1', kind: 'thinking', text: 'only thinking' }],
    }),
    '',
    'returns empty string when only non-text parts exist',
  );
}

// 2. Ticket mention extraction deduplicates referenced tickets from edited prompt text.
{
  const tickets = [
    { id: 't-1', title: 'Fix login bug' },
    { id: 't-2', title: 'Add dark mode' },
  ];
  eq(
    extractTicketIdsFromText('Please work on @"Fix login bug" and @"Add dark mode" (again @"Fix login bug")', tickets),
    ['t-1', 't-2'],
    'extracts unique ticket IDs in order',
  );
  eq(extractTicketIdsFromText('No mentions here', tickets), [], 'returns empty array when no mentions');
}

console.log('chatActions tests passed');
