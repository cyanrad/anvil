import { clampUsagePct, formatResetCountdown, formatUsagePct, ringDash } from './usageMeta.ts';

const eq = (actual: unknown, expected: unknown, label: string): void => {
  const a = JSON.stringify(actual);
  const e = JSON.stringify(expected);
  if (a !== e) throw new Error(`${label}: expected ${e}, got ${a}`);
};

const ok = (cond: boolean, label: string): void => {
  if (!cond) throw new Error(`assertion failed: ${label}`);
};

eq(clampUsagePct(-5), 0, 'clamp negative');
eq(clampUsagePct(42.3), 42.3, 'clamp mid');
eq(clampUsagePct(140), 100, 'clamp >100');
eq(clampUsagePct(Number.NaN), 0, 'clamp NaN');

eq(formatUsagePct(0), '0%', 'fmt 0');
eq(formatUsagePct(26.8), '27%', 'fmt 26.8');
eq(formatUsagePct(99.5), '100%', 'fmt 99.5');
eq(formatUsagePct(100), '100%', 'fmt 100');

const zero = ringDash(10, 0);
eq(zero.visible, false, 'zero arc hidden');
eq(zero.offset, zero.circumference, 'zero offset full circumference');

const half = ringDash(10, 50);
eq(half.visible, true, 'half arc visible');
ok(Math.abs(half.offset - half.circumference / 2) < 1e-6, 'half offset');

const full = ringDash(10, 100);
eq(full.visible, true, 'full arc visible');
ok(Math.abs(full.offset) < 1e-6, 'full offset zero');

const base = Date.parse('2026-12-09T12:00:00Z');
eq(formatResetCountdown('', base), '', 'empty reset');
eq(formatResetCountdown('2026-12-09T11:59:00Z', base), 'resets soon', 'past reset');
eq(formatResetCountdown('2026-12-09T12:45:00Z', base), 'resets in 45m', 'minutes reset');
eq(formatResetCountdown('2026-12-09T16:30:00Z', base), 'resets in 4h 30m', 'hours+mins reset');
eq(formatResetCountdown('2026-12-13T14:00:00Z', base), 'resets in 4d 2h', 'days+hours reset');

console.log('usageMeta tests passed');
