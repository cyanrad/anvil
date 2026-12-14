import {
  serializePrompt,
  splitUserTicketMentions,
  type PromptNode,
} from './promptSerialize.ts';
import { COMPUTER_USE_TOOL, IMAGE_TOOL } from './toolMentions.ts';

const eq = (actual: unknown, expected: unknown, label: string): void => {
  const a = JSON.stringify(actual);
  const e = JSON.stringify(expected);
  if (a !== e) throw new Error(`${label}: expected ${e}, got ${a}`);
};

const t = (data: string): PromptNode => ({ nodeType: 3, nodeName: '#text', data, childNodes: [] });
const el = (name: string, ...childNodes: PromptNode[]): PromptNode => ({
  nodeType: 1,
  nodeName: name,
  childNodes,
  classList: { contains: () => false },
});
const br = (): PromptNode => el('BR');
const div = (...kids: PromptNode[]): PromptNode => el('DIV', ...kids);
const chip = (title: string): PromptNode => ({
  nodeType: 1,
  nodeName: 'SPAN',
  childNodes: [el('SPAN'), el('SPAN', t(title))],
  dataset: { ticketTitle: title },
  classList: { contains: (c: string) => c === 'ticket-chip' },
});
const toolChip = (tool = COMPUTER_USE_TOOL): PromptNode => ({
  nodeType: 1,
  nodeName: 'SPAN',
  childNodes: [t(tool.token)],
  dataset: { toolId: tool.id, toolToken: tool.token },
  classList: { contains: (c: string) => c === 'tool-chip' },
});
const root = (...kids: PromptNode[]): PromptNode => div(...kids);

eq(serializePrompt(root()), '', 'empty editor');
eq(serializePrompt(root(br())), '', 'lone placeholder br');
eq(serializePrompt(root(div(br()))), '', 'lone empty block');
eq(serializePrompt(root(t('Look at '), chip('Login'), t(' please'))), 'Look at @"Login" please', 'chip inline');
eq(serializePrompt(root(t('a'), div(t('b')))), 'a\nb', 'second line as block');
eq(serializePrompt(root(t('a'), div(br()))), 'a\n', 'trailing empty line');
eq(serializePrompt(root(t('a'), div(br()), div(t('c')))), 'a\n\nc', 'empty line between blocks');
eq(serializePrompt(root(div(t('a')), div(t('b')))), 'a\nb', 'all lines as blocks');
eq(serializePrompt(root(div(chip('X'), t(' next')))), '@"X" next', 'chip starting a block');
eq(serializePrompt(root(t('a'), br(), t('b'))), 'a\nb', 'inline br');
eq(serializePrompt(root(t('a'), br())), 'a', 'trailing br holds no extra line');
eq(serializePrompt(root(t('a'), br(), br())), 'a\n', 'double br at end');
eq(serializePrompt(root(t('a'), br(), t(''))), 'a', 'br followed by empty text');
eq(serializePrompt(root(t('x\u00a0y'), t(''), el('SPAN', t('z')))), 'x yz', 'nbsp and inline span');
eq(serializePrompt(root(t('pre\nwrap'))), 'pre\nwrap', 'raw newline text');

const sampleTickets = [
  { id: '1', title: 'Login flow' },
  { id: '2', title: 'Add usage tracker' },
];
eq(
  splitUserTicketMentions('Check @"Login flow" and @"Unknown" then @"Add usage tracker"!', sampleTickets),
  [
    { kind: 'text', text: 'Check ' },
    { kind: 'ticket', ticket: sampleTickets[0], raw: '@"Login flow"' },
    { kind: 'text', text: ' and @"Unknown" then ' },
    { kind: 'ticket', ticket: sampleTickets[1], raw: '@"Add usage tracker"' },
    { kind: 'text', text: '!' },
  ],
  'split quoted ticket mentions',
);

eq(
  serializePrompt(root(toolChip(IMAGE_TOOL), t(' create a logo '), toolChip(), t(' display it'))),
  '#Image create a logo #Computer display it',
  'chips serialize to their own command tokens',
);
eq(
  splitUserTicketMentions('(#IMAGE) #Computer!', []),
  [
    { kind: 'text', text: '(' },
    { kind: 'tool', tool: IMAGE_TOOL, raw: '#IMAGE' },
    { kind: 'text', text: ') ' },
    { kind: 'tool', tool: COMPUTER_USE_TOOL, raw: '#Computer' },
    { kind: 'text', text: '!' },
  ],
  'distinguish image and computer chips in a single message',
);
eq(
  splitUserTicketMentions('Use #Computer Use for @"Login flow" now', sampleTickets),
  [
    { kind: 'text', text: 'Use ' },
    { kind: 'tool', tool: COMPUTER_USE_TOOL, raw: '#Computer Use' },
    { kind: 'text', text: ' for ' },
    { kind: 'ticket', ticket: sampleTickets[0], raw: '@"Login flow"' },
    { kind: 'text', text: ' now' },
  ],
  'split #Computer Use and ticket mentions together',
);

console.log('promptSerialize tests passed');
