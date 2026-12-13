import { z } from 'zod';
import { requestJson } from './request';

const metadata = z.object({
  digest: z.string(),
  media_type: z.string(),
  size: z.int().nonnegative().nullable(),
});

export type RegistryManifest = z.infer<typeof metadata>;

export async function inspectRegistryManifest(id: string, image: string, reference: string, signal: AbortSignal) {
  const query = new URLSearchParams({ image, reference });
  const result = await requestJson(`/api/v1/repos/${encodeURIComponent(id)}/registry-manifest?${query}`, { signal, cache: 'no-store' });
  return metadata.parse(result);
}
