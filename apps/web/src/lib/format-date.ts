const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;

/**
 * Compact relative time for activity rows. Invalid or missing timestamps are
 * reported honestly instead of rendering an empty or invented date.
 */
export const formatRelativeTime = (
  timestamp: string,
  now: Date = new Date(),
): string => {
  const parsed = Date.parse(timestamp);
  if (Number.isNaN(parsed)) return 'Date unavailable';

  const elapsed = now.getTime() - parsed;
  if (elapsed < MINUTE) return 'just now';
  if (elapsed < HOUR) {
    const minutes = Math.floor(elapsed / MINUTE);
    return `${minutes} min ago`;
  }
  if (elapsed < DAY) {
    const hours = Math.floor(elapsed / HOUR);
    return `${hours} hr ago`;
  }

  const days = Math.floor(elapsed / DAY);
  if (days === 1) return 'yesterday';
  if (days < 7) return `${days} days ago`;
  if (days < 30) {
    const weeks = Math.floor(days / 7);
    return `${weeks} wk ago`;
  }
  if (days < 365) {
    const months = Math.floor(days / 30);
    return `${months} mo ago`;
  }

  const years = Math.floor(days / 365);
  return `${years} yr ago`;
};

/** Locale-aware date and time for tooltips and activity timestamps. */
export const formatDateTime = (value: string | number | Date): string =>
  new Date(value).toLocaleString();
