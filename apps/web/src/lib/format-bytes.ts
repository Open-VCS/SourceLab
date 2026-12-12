const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB'] as const;
const defaultNumber = new Intl.NumberFormat(undefined, {
  maximumFractionDigits: 1,
});

/** Display nonnegative byte counts using IEC units and locale-aware numbers. */
export function formatBinaryBytes(bytes: number, number = defaultNumber): string {
  let unit = 0;
  while (bytes >= 1024 && unit < units.length - 1) {
    bytes /= 1024;
    unit++;
  }
  return `${number.format(bytes)} ${units[unit]}`;
}
