import { type UnrealPreview, type UnrealProperty, unrealPropertyKey } from '$lib/api/unreal-preview';

type PropertyTable = UnrealPreview['properties'];
export type UnrealPropertyChange = {
  key: string;
  field: UnrealProperty;
  before?: UnrealProperty;
  after?: UnrealProperty;
};

export function compareUnrealProperties(before?: PropertyTable, after?: PropertyTable): UnrealPropertyChange[] | undefined {
  if (before?.complete === false || after?.complete === false) return;
  const oldValues = new Map(before?.entries.map((entry) => [unrealPropertyKey(entry), entry]));
  const newValues = new Map(after?.entries.map((entry) => [unrealPropertyKey(entry), entry]));
  const result: UnrealPropertyChange[] = [];
  for (const key of new Set([...oldValues.keys(), ...newValues.keys()].sort())) {
    const prev = oldValues.get(key);
    const next = newValues.get(key);
    const field = next ?? prev;
    if (field && (prev?.value !== next?.value || prev?.kind !== next?.kind)) {
      result.push({ key, field, before: prev, after: next });
    }
  }
  return result;
}
