// Both isolated frames orbit a normalized model around (0,0,0). Only a
// finite XYZ position within the existing orbit limits crosses the channel.
/** @param {unknown} value @returns {value is [number, number, number]} */
export function isViewpoint(value) {
  if (!Array.isArray(value) || value.length !== 3 ||
      !value.every((part) => typeof part === 'number' && Number.isFinite(part))) return false;
  const distance = Math.hypot(...value);
  // Accommodate rounding from OrbitControls at the two distance limits.
  return distance >= 1.09 && distance <= 7.01;
}
