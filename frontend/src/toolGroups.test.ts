import type { ChatMessagePart } from './chatTimeline.ts';
import {
  formatDisplayToolName,
  groupDisplayParts,
  normalizeToolMeta,
  SECTION_COLLAPSE_THRESHOLD,
} from './toolGroups.ts';

const eq = <T>(actual: T, expected: T, label: string): void => {
  const a = JSON.stringify(actual);
  const b = JSON.stringify(expected);
  if (a !== b) {
    throw new Error(`${label}: expected ${b}, got ${a}`);
  }
};

const makeTool = (id: string, stepIndex: number, name: string, status: 'running' | 'done' = 'done'): ChatMessagePart => ({
  id,
  kind: 'tool',
  tool: { stepIndex, name, summary: `${name}-${stepIndex}`, output: '', status },
});

// 1. Normalizes equivalent tool names across Claude, Cursor, and Gemini.
{
  eq(normalizeToolMeta('Read'), { key: 'read', singular: 'Read', plural: 'Reads' }, 'Claude Read');
  eq(normalizeToolMeta('view_file'), { key: 'read', singular: 'Read', plural: 'Reads' }, 'Gemini view_file');
  eq(normalizeToolMeta('read'), { key: 'read', singular: 'Read', plural: 'Reads' }, 'Cursor read');
  eq(normalizeToolMeta('StrReplace'), { key: 'edit', singular: 'Edit', plural: 'Edits' }, 'StrReplace');
  eq(normalizeToolMeta('apply_patch'), { key: 'edit', singular: 'Edit', plural: 'Edits' }, 'Codex apply_patch');
  eq(normalizeToolMeta('file_change'), { key: 'edit', singular: 'Edit', plural: 'Edits' }, 'Codex file_change');
  eq(normalizeToolMeta('Bash'), { key: 'command', singular: 'Command', plural: 'Commands' }, 'Bash');
  eq(normalizeToolMeta('run_command'), { key: 'command', singular: 'Command', plural: 'Commands' }, 'Gemini run_command');
  eq(normalizeToolMeta('command_execution'), { key: 'command', singular: 'Command', plural: 'Commands' }, 'Codex command_execution');
  eq(normalizeToolMeta('exec_command'), { key: 'command', singular: 'Command', plural: 'Commands' }, 'Codex exec_command');
  eq(normalizeToolMeta('webSearch').plural, 'Web Searches', 'multi-word plural');
  eq(normalizeToolMeta('find-by-name').singular, 'File Lookup', 'multi-word singular');
  eq(normalizeToolMeta(undefined).singular, 'Tool', 'fallback category');
  eq(
    normalizeToolMeta('steel:get_project_page'),
    {
      key: 'steel • get project page',
      singular: 'Steel • Get Project Page',
      plural: 'Steel • Get Project Page',
    },
    'MCP tool formats as Server • Tool Name',
  );
  eq(
    formatDisplayToolName('plugin-cursor-ee6a5b3b38b58e21-steel:update_ticket'),
    'Steel • Update Ticket',
    'legacy Cursor plugin-dir MCP name formats cleanly',
  );
  eq(
    formatDisplayToolName('plugin-steel-steel:get_project_page'),
    'Steel • Get Project Page',
    'stable Cursor plugin-dir MCP name formats cleanly',
  );
  eq(
    formatDisplayToolName('plugin-huggingface-skills-huggingface-skills:mcp_auth'),
    'Huggingface Skills • MCP Auth',
    'repeated plugin-<x>-<x> MCP name formats with acronym preservation',
  );
  eq(
    formatDisplayToolName('mcp__steel__update_ticket'),
    'Steel • Update Ticket',
    'Claude mcp__<server>__<tool> formats cleanly',
  );
}

// 2. When a section has <= 7 bullet points (including thinking + grouped tool calls),
//    it renders each bullet directly without an outer "x tool calls" wrapper.
{
  const parts: ChatMessagePart[] = [
    { id: 'th-1', kind: 'thinking', text: 'Inspecting...' },
    makeTool('t1', 1, 'getMcpTools'),
    makeTool('t2', 2, 'Read'),
    makeTool('t3', 3, 'view_file'),
    { id: 'th-2', kind: 'thinking', text: 'Checking search...' },
    makeTool('t4', 4, 'Grep'),
    makeTool('t5', 5, 'steel:update_ticket', 'running'),
    { id: 'txt-1', kind: 'text', text: 'Done!' },
  ];
  // Bullets in section: thinking, Get MCP Tools, 2 reads, thinking, 1 search, Steel • Update Ticket = 6 (<= 7)
  const grouped = groupDisplayParts(parts, true);
  eq(grouped.length, 7, '6 direct activity bullets + 1 final text');
  eq(grouped[0].kind, 'part', 'first thinking stays top-level');
  eq(grouped[1].kind, 'tool_group', 'Get MCP Tools grouped');
  eq(grouped[2].kind, 'tool_group', '2 reads grouped');
  if (grouped[2].kind === 'tool_group') {
    eq(grouped[2].count, 2, 'consecutive Read + view_file collapse into 2 reads');
    eq(grouped[2].label, 'Reads', 'plural label');
    eq(grouped[2].parts.length, 2, 'contains exact 2 read requests');
  }
  eq(grouped[3].kind, 'part', 'second thinking stays in chronological order');
  eq(grouped[4].kind, 'tool_group', '1 search grouped');
  if (grouped[4].kind === 'tool_group') {
    eq(grouped[4].count, 1, 'singular search count');
    eq(grouped[4].label, 'Search', 'singular search label');
  }
  eq(grouped[5].kind, 'tool_group', 'MCP call grouped');
  if (grouped[5].kind === 'tool_group') {
    eq(grouped[5].running, true, 'running tool propagates to category group');
  }
  eq(grouped[6].kind, 'part', 'final text stays standalone part');
  if (grouped[6].kind === 'part') eq(grouped[6].partIndex, 7, 'final text keeps original partIndex');
}

// 3. Exact boundary: 7 bullets stays uncollapsed; 8 bullets collapses under "N tool calls"
//    with nested category groups (x reads -> read requests, x edits -> edit requests).
{
  eq(SECTION_COLLAPSE_THRESHOLD, 7, 'threshold is 7 bullets');

  // Exactly 7 bullets: th1, 2 reads, th2, 2 edits, 1 search, 1 command, 1 write -> NOT wrapped
  const sevenBullets: ChatMessagePart[] = [
    { id: 'th-1', kind: 'thinking', text: 'Plan' },
    makeTool('r1', 1, 'Read'),
    makeTool('r2', 2, 'Read'),
    { id: 'th-2', kind: 'thinking', text: 'Apply' },
    makeTool('e1', 3, 'Edit'),
    makeTool('e2', 4, 'StrReplace'),
    makeTool('s1', 5, 'Grep'),
    makeTool('c1', 6, 'Bash'),
    makeTool('w1', 7, 'Write'),
  ];
  const sevenOut = groupDisplayParts(sevenBullets);
  eq(sevenOut.length, 7, '7 bullets stay top-level without outer wrapper');
  eq(sevenOut.every((x) => x.kind !== 'activity_section'), true, 'no activity_section at 7 bullets');

  // Add 1 more bullet (8 bullets total, 9 total tool calls) -> collapses into `9 tool calls`
  const eightBullets: ChatMessagePart[] = [
    ...sevenBullets,
    makeTool('r3', 8, 'Read'),
    makeTool('r4', 9, 'view_file', 'running'),
  ];
  const eightOut = groupDisplayParts(eightBullets, true);
  eq(eightOut.length, 1, '8 bullets collapse into 1 outer activity_section');
  eq(eightOut[0].kind, 'activity_section', 'outer wrapper is activity_section');
  if (eightOut[0].kind === 'activity_section') {
    eq(eightOut[0].id, 'section-th-1', 'section id anchored to first part');
    eq(eightOut[0].count, 9, 'outer count sums all 9 underlying tool calls');
    eq(eightOut[0].label, 'Tool Calls', 'outer label is title cased');
    eq(eightOut[0].running, true, 'outer section reflects running child tool');
    eq(eightOut[0].items.length, 8, 'expands into the 8 Level-1 bullets');

    // Verify nested Level-1 -> Level-2 hierarchy: x tool calls -> x reads -> individual read requests
    eq(eightOut[0].items[0].kind, 'thinking', 'child 0 is thinking');
    eq(eightOut[0].items[1].kind, 'tool_group', 'child 1 is 2 reads');
    if (eightOut[0].items[1].kind === 'tool_group') {
      eq(eightOut[0].items[1].count, 2, 'child 1 has 2 reads');
      eq(eightOut[0].items[1].label, 'Reads', 'child 1 label is Reads');
      eq(eightOut[0].items[1].parts.map((p) => p.id), ['r1', 'r2'], 'child 1 expands into exact read requests');
    }
    eq(eightOut[0].items[3].kind, 'tool_group', 'child 3 is 2 edits');
    if (eightOut[0].items[3].kind === 'tool_group') {
      eq(eightOut[0].items[3].count, 2, 'child 3 has 2 edits');
      eq(eightOut[0].items[3].label, 'Edits', 'child 3 label is Edits');
      eq(eightOut[0].items[3].parts.map((p) => p.id), ['e1', 'e2'], 'child 3 expands into exact edit requests');
    }
    eq(eightOut[0].items[7].kind, 'tool_group', 'child 7 is trailing 2 reads');
    if (eightOut[0].items[7].kind === 'tool_group') {
      eq(eightOut[0].items[7].running, true, 'trailing reads group is running');
    }
  }
}

// 4. Prose splits sections independently; pure thinking (>7) does not create "0 tool calls";
//    single MCP tool hides redundant "1" prefix.
{
  const pureThinking = Array.from({ length: 9 }, (_, i) => ({
    id: `th-${i}`,
    kind: 'thinking' as const,
    text: `Step ${i}`,
  }));
  const pureOut = groupDisplayParts(pureThinking, true);
  eq(pureOut.length, 9, 'pure thinking never wraps into 0 tool calls');
  eq(pureOut.every((x) => x.kind === 'part'), true, 'all pure thinking items stay standalone parts');

  const single = groupDisplayParts([makeTool('m1', 1, 'steel:get_project_page')]);
  eq(single.length, 1, 'single MCP tool grouped');
  if (single[0].kind === 'tool_group') {
    eq(single[0].label, 'Steel • Get Project Page', 'clean Server • Tool label');
    eq(single[0].showCount, false, 'hides leading 1 for single MCP tool');
  }

  const repeated = groupDisplayParts([
    makeTool('m1', 1, 'steel:get_project_page'),
    makeTool('m2', 2, 'steel:get_project_page'),
  ]);
  if (repeated[0].kind === 'tool_group') {
    eq(repeated[0].showCount, true, 'shows count for 2+ consecutive identical MCP calls');
    eq(repeated[0].count, 2, 'counts both MCP calls');
  }

  eq(formatDisplayToolName('getMcpTools'), 'Get MCP Tools', 'humanizes camelCase tool names');
}

// 5. Cards and groups agree across provider spellings without rewriting the original call.
{
  for (const name of ['get_mcp_tool', 'get-mcp-tool', 'getMCPTool', 'GetMcpTool', 'GET_MCP_TOOL', 'Get MCP Tool']) {
    eq(formatDisplayToolName(name), 'Get MCP Tool', `display ${name}`);
  }
  eq(formatDisplayToolName('thinking'), 'Thinking', 'plain lowercase');
  eq(formatDisplayToolName('ReadFile'), 'Read File', 'PascalCase tool');
  eq(formatDisplayToolName('fetchHTTPResponse'), 'Fetch HTTP Response', 'acronym followed by a word');
  eq(formatDisplayToolName('mcp__steel__getMCPTool'), 'Steel • Get MCP Tool', 'MCP namespace');
  eq(formatDisplayToolName('mcp__steel__computer_click'), 'Computer Use • Click', 'Claude computer_click');
  eq(formatDisplayToolName('steel_computer:computer_screenshot'), 'Computer Use • Screenshot', 'Gemini computer_screenshot');
  eq(formatDisplayToolName('plugin-steel-steel:computer_type'), 'Computer Use • Type', 'Cursor computer_type');
  const calls = [makeTool('t1', 1, 'get_mcp_tool'), makeTool('t2', 2, 'getMcpTool')];
  const grouped = groupDisplayParts(calls);
  eq(grouped.length, 1, 'matching labels group together');
  const first = grouped[0];
  if (first.kind !== 'tool_group') throw new Error('expected tool group');
  eq(first.label, 'Get MCP Tool', 'group matches expanded cards');
  eq(first.parts[0].tool?.name, 'get_mcp_tool', 'raw provider name stays intact');
}

console.log('toolGroups tests passed');
