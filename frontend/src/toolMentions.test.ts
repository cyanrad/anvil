import {
  COMPUTER_USE_TOOL,
  findHashToolTrigger,
  hashToolCandidates,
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

eq(hashToolCandidates(''), [COMPUTER_USE_TOOL], 'empty query returns Computer Use');
eq(hashToolCandidates('comp'), [COMPUTER_USE_TOOL], 'substring match on name');
eq(hashToolCandidates('screen'), [COMPUTER_USE_TOOL], 'substring match on description');
eq(hashToolCandidates('nonexistent-xyz'), [], 'no match');

console.log('toolMentions tests passed');
