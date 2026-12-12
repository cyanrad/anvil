const MINUTE_MS = 60_000;
const HOUR_MS = 60 * MINUTE_MS;
const DAY_MS = 24 * HOUR_MS;
const MONTH_MS = 30 * DAY_MS;
const YEAR_MS = 365 * DAY_MS;

export const formatTimeSince = (isoTimestamp: string, nowMs: number = Date.now()): string => {
  const createdMs = Date.parse(isoTimestamp);
  if (Number.isNaN(createdMs)) return '';

  const elapsed = Math.max(0, nowMs - createdMs);

  if (elapsed < HOUR_MS) {
    const mins = Math.max(1, Math.floor(elapsed / MINUTE_MS));
    return mins === 1 ? '1 min' : `${mins} mins`;
  }
  if (elapsed < DAY_MS) {
    const hours = Math.floor(elapsed / HOUR_MS);
    return hours === 1 ? '1 hour' : `${hours} hours`;
  }
  if (elapsed < MONTH_MS) {
    const days = Math.floor(elapsed / DAY_MS);
    return days === 1 ? '1 day' : `${days} days`;
  }
  if (elapsed < YEAR_MS) {
    const months = Math.floor(elapsed / MONTH_MS);
    return months === 1 ? '1 month' : `${months} months`;
  }
  const years = Math.floor(elapsed / YEAR_MS);
  return years === 1 ? '1 year' : `${years} years`;
};
