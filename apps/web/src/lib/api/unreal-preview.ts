import { z } from 'zod';
import { unrealGraphsSchema } from '../repositories/unreal-graphs';
import { unrealMaterialInstanceSchema } from '../repositories/unreal-material-instance';
import { unrealWidgetTreeSchema } from '../repositories/unreal-widgets';

export const unrealPreviewByteLimit = 4 * 1024 * 1024;
const row = z.object({ name: z.string().max(360), class: z.string().max(360) });
const dependency = z.object({ path: z.string().min(3).max(180), imported: z.boolean(), soft: z.boolean() }).refine((item) => item.imported || item.soft);
const dependencies = z.object({ complete: z.boolean(), entries: z.array(dependency).max(256) }).refine(
  ({ entries }) => new Set(entries.map(({ path }) => path)).size === entries.length,
);
const property = z.object({
  object: z.string().min(1).max(120), class: z.string().max(120), row: z.string().max(120).nullable(), name: z.string().min(1).max(120),
  kind: z.enum(['Boolean', 'Integer', 'Unsigned integer', 'Float', 'Double', 'String', 'Name', 'Enum', 'Soft object reference', 'Object reference']),
  value: z.string().max(180),
});
export const unrealPropertyKey = (entry: z.infer<typeof property>) => JSON.stringify([entry.class, entry.object, entry.row, entry.name]);
const properties = z.object({ complete: z.boolean(), entries: z.array(property).max(128) }).transform(({ complete, entries }) => ({
  complete: complete && new Set(entries.map(unrealPropertyKey)).size === entries.length, entries,
}));
const thumbnailInfo = z.object({
  width: z.number().int().min(1).max(512), height: z.number().int().min(1).max(512), mime: z.enum(['image/png', 'image/jpeg']),
});
const textureInfo = z.object({
  name: z.string().min(1).max(120),
  sourceSize: z.object({ width: z.number().int().positive(), height: z.number().int().positive() }).optional(),
  sourceFormat: z.string().max(48).optional(),
  pixelFormat: z.string().max(48).optional(),
  compressionSettings: z.string().max(48).optional(),
  sourceCompression: z.string().max(48).optional(),
  srgb: z.boolean().optional(),
  thumbnail: thumbnailInfo.optional(),
});
const validated = z.object({
  texture: textureInfo.optional(),
  blueprint: z.object({ name: z.string().min(1).max(120), thumbnail: thumbnailInfo }).optional(),
  savedBy: z.string().min(1).max(32).nullable(), packageName: z.string().max(360), objectVersion: z.number().int(),
  nameCount: z.number().int().nonnegative(), importCount: z.number().int().nonnegative(), exportCount: z.number().int().nonnegative(),
  imports: z.array(row.extend({ package: z.string().max(360) })).max(64), exports: z.array(row).max(64),
  dependencies, properties,
  graphs: z.unknown().optional().transform((input) => input == null ? undefined : unrealGraphsSchema.safeParse(input).data ?? { complete: false, entries: [] }),
  widgetTree: z.unknown().optional().transform((input) => unrealWidgetTreeSchema.safeParse(input).data),
  materialInstance: z.unknown().optional().transform((input) => input == null ? undefined : unrealMaterialInstanceSchema.safeParse(input).data ?? { complete: false, parent: null, parameters: [] }),
});

export type UnrealPreview = z.infer<typeof validated> & { thumbnailBytes?: ArrayBuffer };
export type UnrealThumbnail = z.infer<typeof thumbnailInfo>;
export type UnrealTexture = z.infer<typeof textureInfo>;
export type UnrealDependency = z.infer<typeof dependency>;
export type UnrealProperty = z.infer<typeof property>;

// Both immutable file bytes and the parser use the same-origin binary boundary.
async function readBytes(url: string, limit: number, signal: AbortSignal): Promise<ArrayBuffer> {
  const response = await fetch(url, { signal, mode: 'same-origin', redirect: 'error', cache: 'no-store' });
  if (!response.ok || !response.body || Number(response.headers.get('content-length')) > limit) throw new Error('Preview unavailable');
  const stream = response.body.getReader();
  const chunks: Uint8Array<ArrayBufferLike>[] = [];
  let size = 0;
  try {
    for (;;) {
      const { done, value } = await stream.read();
      if (done) break;
      size += value.byteLength;
      if (size > limit) throw new Error('Preview exceeds its byte limit');
      chunks.push(value);
    }
  } finally {
    await stream.cancel().catch(() => undefined);
  }
  const bytes = new Uint8Array(size);
  let offset = 0;
  for (const chunk of chunks) {
    bytes.set(chunk, offset);
    offset += chunk.byteLength;
  }
  return bytes.buffer;
}

export async function inspectUnrealPackage(
  repoId: string, file: { path: string; revision: string }, signal: AbortSignal, includeProperties = false, includeGraphs = false, includeThumbnail = false,
): Promise<UnrealPreview> {
  const query = new URLSearchParams({ path: file.path, revision: file.revision });
  const transfer = AbortSignal.any([signal, AbortSignal.timeout(32_000)]);
  const [asset, wasm] = await Promise.all([
    readBytes(`/api/v1/repos/${encodeURIComponent(repoId)}/unreal-metadata-preview?${query}`, unrealPreviewByteLimit, transfer),
    readBytes('/unreal-metadata.wasm', 512 * 1024, transfer),
  ]);
  const inspection = AbortSignal.any([signal, AbortSignal.timeout(2_000)]);
  inspection.throwIfAborted();
  const worker = new Worker('/unreal-metadata-worker.js');
  try {
    return await new Promise<UnrealPreview>((resolve, reject) => {
      const abort = () => reject(inspection.reason);
      const finish = () => inspection.removeEventListener('abort', abort);
      inspection.addEventListener('abort', abort, { once: true });
      worker.onmessage = (event: MessageEvent<unknown>) => {
        finish();
        const parsed = z.object({
          ok: z.literal(true), value: validated,
          image: z.instanceof(ArrayBuffer).refine((image) => image.byteLength > 0 && image.byteLength <= 256 * 1024).optional(),
        }).safeParse(event.data);
        if (parsed.success) resolve({ ...parsed.data.value, thumbnailBytes: parsed.data.image });
        else reject(new Error('Unsupported Unreal package'));
      };
      worker.onerror = () => { finish(); reject(new Error('Unreal parser failed')); };
      try {
        worker.postMessage({ asset, wasm, includeProperties, includeGraphs, includeThumbnail }, [asset, wasm]);
      } catch (error) {
        finish();
        reject(error);
      }
    });
  } finally {
    worker.terminate();
  }
}
