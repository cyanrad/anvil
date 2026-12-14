import {
  COMPUTER_USE_TOOL,
  IMAGE_TOOL,
  findHashToolTrigger,
  hashToolCandidates,
  splitHashToolSegments,
} from './toolMentions.ts';

const eq = (actual: unknown, expected: unknown, label: string): void => {
  const a = JSON.stringify(actual);
  const e = JSON.stringify(expected);
  if (a !== e) throw new Error(`${label}: expected ${e}, got ${a}`);
};

eq(findHashToolTrigger('#'), { atIndex: 0, query: '' }, 'bare # at start');
eq(findHashToolTrigger('#comp'), { atIndex: 0, query: 'comp' }, 'partial query');
eq(findHashToolTrigger('please #Computer U'), { atIndex: 7, query: 'Computer U' }, 'multi-word query after space');
eq(findHashToolTrigger('# Heading'), null, 'markdown heading ignored');
eq(findHashToolTrigger('https://example.com#comp'), null, 'url fragment ignored');
eq(findHashToolTrigger('word#comp'), null, 'mid-word hash ignored');

eq(hashToolCandidates(''), [COMPUTER_USE_TOOL], 'computer available by default');
eq(hashToolCandidates('', true), [COMPUTER_USE_TOOL, IMAGE_TOOL], 'image-capable provider');
eq(hashToolCandidates('iMa', true), [IMAGE_TOOL], 'image query is case insensitive');
eq(hashToolCandidates('image', false), [], 'image hidden without provider capability');
eq(hashToolCandidates('comp'), [COMPUTER_USE_TOOL], 'substring match on name');
eq(hashToolCandidates('screen'), [COMPUTER_USE_TOOL], 'substring match on description');
eq(hashToolCandidates('nonexistent-xyz'), [], 'no match');

for (const raw of ['#Computer', '#computer-use', '#computer_use', '#"Computer Use"', '#Computer Use']) {
  eq(splitHashToolSegments(raw), [{ kind: 'tool', tool: COMPUTER_USE_TOOL, raw }], `recognize ${raw}`);
}
const plain = 'https://host/#image word#Computer #ComputerUser #images # Heading';
eq(splitHashToolSegments(plain), [{ kind: 'text', text: plain }], 'ignore fragments and partial commands');
eq(
  splitHashToolSegments('@"Add #Computer support" #Image'),
  [
    { kind: 'text', text: '@"Add #Computer support" ' },
    { kind: 'tool', tool: IMAGE_TOOL, raw: '#Image' },
  ],
  'commands inside ticket titles stay inert',
);

console.log('toolMentions tests passed');
