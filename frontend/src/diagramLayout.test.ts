import { card, connector, fit, layout } from './diagramLayout.ts';

const check = (ok: boolean, message: string) => { if (!ok) throw new Error(message); };
const nodes = ['one', 'two', 'three', 'external'].map(id => ({ id, label: id, role: id, paths: [] }));
const edges = [
  { from: 'one', to: 'two', label: 'calls' },
  { from: 'two', to: 'one', label: 'returns' },
  { from: 'two', to: 'three', label: 'writes' },
];
const positions = layout(nodes, edges);
check(Object.keys(positions).length === nodes.length, 'include cyclic and isolated nodes');
const saved = { two: positions.one };
const moved = layout(nodes, edges, saved);
check(moved.two === saved.two && moved.one.y !== moved.two.y, 'keep moved nodes and avoid overlaps');
const view = fit(moved, 680, 410);
for (const { x, y } of Object.values(moved)) {
  check(view.x + (x - card.w / 2) * view.scale >= 0 && view.x + (x + card.w / 2) * view.scale <= 680, 'fit width');
  check(view.y + (y - card.h / 2) * view.scale >= 0 && view.y + (y + card.h / 2) * view.scale <= 410, 'fit height');
}
const forward = connector(positions.one, positions.two, true);
const reverse = connector(positions.two, positions.one, true);
check(forward.y !== reverse.y, 'separate two-way links');
check(!connector(positions.one, positions.one, false).path.includes('NaN'), 'overlapping nodes');
console.log('diagram layout tests passed');
