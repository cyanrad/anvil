import type { DiagramEdge, DiagramNode } from '../bindings/steel/internal/store/models.js';

export type Point = { x: number; y: number };
export type Positions = Record<string, Point>;
export const card = { w: 214, h: 108 };

// Breadth-first layers keep dependencies near their callers. Pick a stable
// seed when a cycle has no source; disconnected components still get a slot.
export function layout(nodes: DiagramNode[], edges: DiagramEdge[], saved: Positions = {}): Positions {
  const rest = new Set(nodes.map(n => n.id));
  const targets = new Set(edges.map(e => e.to));
  const layers: string[][] = [];
  let layer = [...rest].filter(id => !targets.has(id));
  while (rest.size) {
    if (!layer.length) layer = [[...rest][0]];
    for (const id of layer) rest.delete(id);
    layers.push(layer);
    layer = [...new Set(edges.filter(e => layer.includes(e.from) && rest.has(e.to)).map(e => e.to))];
  }
  const positions: Positions = Object.create(null);
  for (const { id } of nodes) {
    if (Number.isFinite(saved[id]?.x) && Number.isFinite(saved[id]?.y)) positions[id] = saved[id];
  }
  layers.forEach((ids, col) => {
    ids.forEach((id, row) => {
      if (positions[id]) return;
      const x = col * 384;
      let y = (row - (ids.length - 1) / 2) * 188;
      while (Object.values(positions).some(p => Math.abs(x - p.x) < card.w + 24 && Math.abs(y - p.y) < card.h + 24)) {
        y += 188;
      }
      positions[id] = { x, y };
    });
  });
  return positions;
}

export function fit(positions: Positions, width: number, height: number) {
  const points = Object.values(positions);
  if (!points.length || !width || !height) return { x: width / 2, y: height / 2, scale: 1 };
  const xs = points.map(p => p.x), ys = points.map(p => p.y);
  const left = Math.min(...xs), top = Math.min(...ys);
  const right = Math.max(...xs), bottom = Math.max(...ys);
  const scale = Math.min(1.15, width / (right - left + card.w + 120), height / (bottom - top + card.h + 128));
  return { x: (width - (left + right) * scale) / 2, y: (height - (top + bottom) * scale) / 2, scale };
}

// Clip the connector at both card boundaries, with a separate lane for return traffic.
export function connector(a: Point, b: Point, paired: boolean) {
  const dx = b.x - a.x, dy = b.y - a.y;
  const horizontal = Math.abs(dx) * card.h >= Math.abs(dy) * card.w;
  const sign = Math.sign(horizontal ? dx : dy) || 1;
  const lane = paired ? 21 * sign : 0;
  const x = (a.x + b.x) / 2, y = (a.y + b.y) / 2;
  if (horizontal) {
    const gap = sign * (card.w / 2 + 5);
    return {
      path: `M${a.x + gap},${a.y + lane} C${x},${a.y + lane} ${x},${b.y + lane} ${b.x - gap},${b.y + lane}`,
      x, y: y + lane,
    };
  }
  const gap = sign * (card.h / 2 + 5);
  return {
    path: `M${a.x + lane},${a.y + gap} C${a.x + lane},${y} ${b.x + lane},${y} ${b.x + lane},${b.y - gap}`,
    x: x + lane, y: y + lane,
  };
}
