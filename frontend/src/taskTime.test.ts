import { formatTimeSince } from './taskTime.ts';

const eq = (actual: string, expected: string, label: string): void => {
  if (actual !== expected) throw new Error(`${label}: expected "${expected}", got "${actual}"`);
};

const base = Date.parse('2026-12-09T12:00:00Z');
const ago = (ms: number): string => new Date(base - ms).toISOString();

eq(formatTimeSince(ago(10_000), base), '1 min', 'under 1 minute floors to 1 min');
eq(formatTimeSince(ago(60_000), base), '1 min', '1 minute');
eq(formatTimeSince(ago(45 * 60_000), base), '45 mins', '45 minutes');
eq(formatTimeSince(ago(60 * 60_000), base), '1 hour', '1 hour');
eq(formatTimeSince(ago(5 * 3_600_000 + 30 * 60_000), base), '5 hours', 'only shows single largest unit (hours)');
eq(formatTimeSince(ago(24 * 3_600_000), base), '1 day', '1 day');
eq(formatTimeSince(ago(12 * 86_400_000 + 4 * 3_600_000), base), '12 days', 'only shows single largest unit (days)');
eq(formatTimeSince(ago(35 * 86_400_000), base), '1 month', '1 month');
eq(formatTimeSince(ago(400 * 86_400_000), base), '1 year', '1 year');
eq(formatTimeSince('not-a-date', base), '', 'invalid timestamp returns empty string');

console.log('taskTime tests passed');
