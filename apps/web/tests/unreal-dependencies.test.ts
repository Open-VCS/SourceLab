import { describe, expect, it } from 'vitest';
import type { UnrealDependency } from '$lib/api/unreal-preview';
import { compareUnrealDependencies } from '$lib/repositories/unreal-dependencies';

const dependency = (path: string, imported = true, soft = false): UnrealDependency => ({ path, imported, soft });
const table = (...entries: UnrealDependency[]) => ({ entries, complete: true });

describe('recorded Unreal dependency differences', () => {
  it('distinguishes additions, removals, reference kind changes and unchanged paths', () => {
    const added = dependency('/Game/Effects/New');
    const removed = dependency('/Game/Effects/Old');
    const oldKind = dependency('/Game/Effects/Shared');
    const newKind = dependency('/Game/Effects/Shared', true, true);
    const stable = dependency('/Script/Engine');
    expect(compareUnrealDependencies(table(removed, oldKind, stable), table(newKind, stable, added))).toEqual([
      { path: added.path, after: added, before: undefined },
      { path: removed.path, before: removed, after: undefined },
      { path: oldKind.path, before: oldKind, after: newKind },
    ]);
    expect(compareUnrealDependencies(table(stable), table(stable))).toEqual([]);
  });

  it('compares a single available side only for actual additions or removals, never a partial table', () => {
    const item = dependency('/Script/Engine');
    expect(compareUnrealDependencies(undefined, table(item))).toEqual([{ path: item.path, after: item, before: undefined }]);
    expect(compareUnrealDependencies(table(item), undefined)).toEqual([{ path: item.path, after: undefined, before: item }]);
    expect(compareUnrealDependencies(table(item), { ...table(), complete: false })).toBeUndefined();
  });
});
