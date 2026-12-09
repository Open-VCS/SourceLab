import { z } from 'zod';

const name = z.string().min(1).max(120);
const exportId = z.number().int().min(1).max(8192);
const entry = z.object({
  id: exportId,
  parent: exportId.nullable(),
  name,
  class: name,
  slotClass: name.nullable(),
});

export const unrealWidgetTreeSchema = z.object({
  complete: z.boolean(),
  entries: z.array(entry).min(1).max(128),
}).refine(({ entries }) => {
  const depths = new Map<number, number>();
  for (const [position, node] of entries.entries()) {
    if (depths.has(node.id)) return false;
    if (position === 0) {
      if (node.parent !== null || node.slotClass !== null) return false;
      depths.set(node.id, 0);
      continue;
    }
    if (node.parent === null || node.slotClass === null) return false;
    const parentDepth = depths.get(node.parent);
    if (parentDepth === undefined || parentDepth >= 15) return false;
    depths.set(node.id, parentDepth + 1);
  }
  return true;
});

export type UnrealWidgetTree = z.infer<typeof unrealWidgetTreeSchema>;
export type UnrealWidget = z.infer<typeof entry>;
