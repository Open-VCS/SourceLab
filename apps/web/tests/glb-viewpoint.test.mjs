import { expect, test } from 'vitest';
import { isViewpoint } from '../src/lib/glb-viewpoint.mjs';

test('accepts only finite bounded orbit positions from the comparison channel', () => {
  expect(isViewpoint([1.4, 1, 2.3])).toBe(true);
  expect(isViewpoint([1.1, 0, 0])).toBe(true);
  for (const position of [null, {}, [], [2, 0], [1, 2, 1, 1], ['2', 0, 0], [0, 0, 0], [8, 0, 0], [2, NaN, 0], [2, Infinity, 0]]) {
    expect(isViewpoint(position)).toBe(false);
  }
});
