import {
  HISTORY_COLLAPSE_STORAGE_KEY,
  deserializeCollapsedProjects,
  loadCollapsedProjects,
  saveCollapsedProjects,
  serializeCollapsedProjects,
  toggleCollapsedProject,
} from './historyCollapse.ts';

const eq = (actual: unknown, expected: unknown, label: string): void => {
  const a = JSON.stringify(actual);
  const e = JSON.stringify(expected);
  if (a !== e) throw new Error(`${label}: expected ${e}, got ${a}`);
};

const ids = (s: ReadonlySet<string>): string[] => [...s].sort();

// Deserialize tolerates missing, corrupt, and wrongly-shaped data.
eq(ids(deserializeCollapsedProjects(null)), [], 'null');
eq(ids(deserializeCollapsedProjects('')), [], 'empty string');
eq(ids(deserializeCollapsedProjects('{not json')), [], 'corrupt json');
eq(ids(deserializeCollapsedProjects('{"a":true}')), [], 'object instead of array');
eq(ids(deserializeCollapsedProjects('["b","a",3,null,""]')), ['a', 'b'], 'drops non-string and empty ids');

// Serialize is stable regardless of insertion order.
eq(serializeCollapsedProjects(new Set(['z', 'a'])), '["a","z"]', 'sorted serialize');

// Toggle adds then removes without mutating the input.
const start = new Set(['a']);
const added = toggleCollapsedProject(start, 'b');
eq(ids(added), ['a', 'b'], 'toggle adds');
eq(ids(start), ['a'], 'toggle does not mutate input');
eq(ids(toggleCollapsedProject(added, 'a')), ['b'], 'toggle removes');

// Round-trip through a storage stub, including missing and throwing storage.
const mem = new Map<string, string>();
const storage = {
  getItem: (k: string) => mem.get(k) ?? null,
  setItem: (k: string, v: string) => void mem.set(k, v),
};
saveCollapsedProjects(new Set(['p2', 'p1']), storage);
eq(mem.get(HISTORY_COLLAPSE_STORAGE_KEY), '["p1","p2"]', 'saved under key');
eq(ids(loadCollapsedProjects(storage)), ['p1', 'p2'], 'round trip');
eq(ids(loadCollapsedProjects(null)), [], 'no storage');
const throwing = {
  getItem: (): string => {
    throw new Error('denied');
  },
  setItem: (): void => {
    throw new Error('quota');
  },
};
eq(ids(loadCollapsedProjects(throwing)), [], 'throwing getItem');
saveCollapsedProjects(new Set(['x']), throwing);

console.log('historyCollapse tests passed');
