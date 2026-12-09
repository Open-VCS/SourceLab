import type { UnrealDependency, UnrealPreview } from '$lib/api/unreal-preview';

type DependencyTable = UnrealPreview['dependencies'];
export type UnrealDependencyChange = {
  path: string;
  before?: UnrealDependency;
  after?: UnrealDependency;
};

export function compareUnrealDependencies(
  before?: DependencyTable, after?: DependencyTable,
): UnrealDependencyChange[] | undefined {
  if (before?.complete === false || after?.complete === false) return;
  const oldEntries = new Map(before?.entries.map((entry) => [entry.path, entry]));
  const newEntries = new Map(after?.entries.map((entry) => [entry.path, entry]));
  const changes: UnrealDependencyChange[] = [];
  for (const path of new Set([...oldEntries.keys(), ...newEntries.keys()].sort())) {
    const prev = oldEntries.get(path);
    const next = newEntries.get(path);
    if (prev?.imported !== next?.imported || prev?.soft !== next?.soft) {
      changes.push({ path, before: prev, after: next });
    }
  }
  return changes;
}

export function unrealDependencyLabel(entry?: UnrealDependency): string {
  if (!entry) return 'Not recorded';
  if (entry.imported && entry.soft) return 'Import and soft reference';
  return entry.imported ? 'Import' : 'Soft reference';
}
