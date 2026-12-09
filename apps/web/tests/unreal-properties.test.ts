import { describe, expect, it } from 'vitest';
import type { UnrealProperty } from '$lib/api/unreal-preview';
import { compareUnrealProperties } from '$lib/repositories/unreal-properties';

const value = (field: Partial<UnrealProperty> = {}): UnrealProperty => ({
  class: 'DataTable', object: 'GameSettings', row: 'Campaign', name: 'Lives', kind: 'Integer', value: '3', ...field,
});
const table = (...entries: UnrealProperty[]) => ({ entries, complete: true });

describe('selected Unreal property differences', () => {
  it('uses the object, class, row and field as identity, preserving integer precision and distinguishing types', () => {
    const otherRow = value({ row: 'Survival' });
    const before = value({ value: '9007199254740993' });
    const after = value({ value: '9007199254740992' });
    expect(compareUnrealProperties(table(before, otherRow), table(after, otherRow))).toMatchObject([
      { before, after, field: after },
    ]);
    expect(compareUnrealProperties(table(before), table({ ...before, kind: 'String' }))).toHaveLength(1);
    expect(compareUnrealProperties(table(otherRow), table(otherRow))).toEqual([]);
  });

  it('suppresses an incomplete comparison instead of treating omitted fields as removals', () => {
    expect(compareUnrealProperties(table(value()), { ...table(), complete: false })).toBeUndefined();
  });
});
