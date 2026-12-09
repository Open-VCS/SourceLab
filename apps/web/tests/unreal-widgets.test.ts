import { describe, expect, it } from 'vitest';
import { unrealWidgetTreeSchema } from '../src/lib/repositories/unreal-widgets';

const root = { id: 1, parent: null, name: 'Canvas', class: 'CanvasPanel', slotClass: null };
const child = { id: 2, parent: 1, name: 'Text', class: 'TextBlock', slotClass: 'CanvasPanelSlot' };
const accepts = (...entries: unknown[]) => unrealWidgetTreeSchema.safeParse({ complete: false, entries }).success;

describe('Unreal widget snapshots', () => {
  it('accepts a bounded partial hierarchy', () => {
    expect(accepts(root, child)).toBe(true);
  });
  it('rejects ambiguous, cyclic, or unresolved parent references', () => {
    expect(accepts(root, root)).toBe(false);
    expect(accepts(root, { ...child, parent: 2 })).toBe(false);
    expect(accepts(root, { ...child, parent: 3 })).toBe(false);
    expect(accepts(root, { ...child, parent: null })).toBe(false);
  });
  it('rejects excessive browser rendering depth', () => {
    const nodes = Array.from({ length: 16 }, (_, i) => ({ ...child, id: i + 2, parent: i + 1 }));
    expect(accepts(root, ...nodes.slice(0, -1))).toBe(true);
    expect(accepts(root, ...nodes)).toBe(false);
  });
});
