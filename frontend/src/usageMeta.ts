export const clampUsagePct = (pct: number): number => {
  if (!Number.isFinite(pct) || pct <= 0) return 0;
  if (pct >= 100) return 100;
  return pct;
};

export const formatUsagePct = (pct: number): string => `${Math.round(clampUsagePct(pct))}%`;

export const ringDash = (
  radius: number,
  pct: number,
): { circumference: number; offset: number; visible: boolean } => {
  const clamped = clampUsagePct(pct);
  const circumference = 2 * Math.PI * radius;
  const offset = circumference * (1 - clamped / 100);
  return {
    circumference,
    offset,
    visible: clamped > 0.05,
  };
};

export const formatResetCountdown = (iso: string, nowMs: number = Date.now()): string => {
  const trimmed = iso.trim();
  if (!trimmed) return '';
  const targetMs = Date.parse(trimmed);
  if (Number.isNaN(targetMs)) return '';
  const diffMs = targetMs - nowMs;
  if (diffMs <= 0) return 'resets soon';

  const totalMinutes = Math.floor(diffMs / 60_000);
  if (totalMinutes < 1) return 'resets in <1m';

  const days = Math.floor(totalMinutes / (60 * 24));
  const hours = Math.floor((totalMinutes % (60 * 24)) / 60);
  const minutes = totalMinutes % 60;

  if (days > 0) {
    return hours > 0 ? `resets in ${days}d ${hours}h` : `resets in ${days}d`;
  }
  if (hours > 0) {
    return minutes > 0 ? `resets in ${hours}h ${minutes}m` : `resets in ${hours}h`;
  }
  return `resets in ${minutes}m`;
};
