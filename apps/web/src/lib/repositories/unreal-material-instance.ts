import { z } from 'zod';

const parameter = z.object({
  kind: z.enum(['scalar', 'vector', 'texture', 'staticSwitch', 'staticComponentMask', 'doubleVector', 'runtimeVirtualTexture', 'sparseVolumeTexture', 'font']),
  name: z.string().min(1).max(180), association: z.string().max(80),
  index: z.number().int().min(-2_147_483_648).max(2_147_483_647), value: z.string().max(360),
});
export type UnrealMaterialParameter = z.infer<typeof parameter>;
export const materialParameterKey = (p: UnrealMaterialParameter) => JSON.stringify([p.kind, p.name, p.association, p.index]);
export const unrealMaterialInstanceSchema = z.object({
  complete: z.boolean(), parent: z.string().max(360).nullable(), parameters: z.array(parameter).max(256),
}).refine(({ parameters }) => new Set(parameters.map(materialParameterKey)).size === parameters.length);
export type UnrealMaterialInstance = z.infer<typeof unrealMaterialInstanceSchema>;

export function compareMaterialInstances(before?: UnrealMaterialInstance, after?: UnrealMaterialInstance) {
  const old = new Map(before?.parameters.map((p) => [materialParameterKey(p), p]));
  const next = new Map(after?.parameters.map((p) => [materialParameterKey(p), p]));
  return [...new Set([...old.keys(), ...next.keys()])].sort().flatMap((key) => {
    const a = old.get(key);
    const b = next.get(key);
    const entry = b ?? a;
    return entry && a?.value !== b?.value ? [{ key, entry, before: a?.value, after: b?.value }] : [];
  });
}
