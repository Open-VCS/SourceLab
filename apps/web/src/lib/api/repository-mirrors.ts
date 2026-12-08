import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const directionSchema = z.enum(['pull', 'push', 'two_way']);
const peerSchema = z.object({
  id: z.string().min(1),
  label: z.string().min(1),
  kind: z.enum(['git', 'lore']),
  branch: z.string().min(1),
});
const timestamp = z.union([z.number().int(), z.string()]).nullish();
const mirrorSchema = z.object({
  id: z.string().min(1),
  local_branch: z.string().min(1),
  peer_ref: z.string().min(1),
  peer_branch: z.string().min(1),
  direction: directionSchema,
  overwrite: z.boolean(),
  interval_minutes: z.number().int().positive(),
  enabled: z.boolean(),
  status: z.string(),
  last_run: timestamp,
  next_due: timestamp,
  review_id: z.string().nullish(),
  running: z.boolean(),
});
const listingSchema = z.object({
  available: z.boolean().default(true),
  peers: z.array(peerSchema),
  mirrors: z.array(mirrorSchema),
});

export type Mirror = z.infer<typeof mirrorSchema>;
export type MirrorDirection = z.infer<typeof directionSchema>;
export type MirrorListing = z.infer<typeof listingSchema>;
export type MirrorOptions = Pick<Mirror, 'direction' | 'overwrite' | 'interval_minutes' | 'enabled'>;
type MirrorCreate = MirrorOptions & Pick<Mirror, 'local_branch' | 'peer_ref'>;

const path = (repository: string, mirror?: string) =>
  `/api/v1/repos/${encodeURIComponent(repository)}/mirrors${mirror ? `/${encodeURIComponent(mirror)}` : ''}`;

export async function listMirrors(repository: string, signal?: AbortSignal) {
  return listingSchema.parse(await requestJson(path(repository), { cache: 'no-store', signal }));
}

export async function createMirror(repository: string, input: MirrorCreate) {
  await requestJson(path(repository), {
    method: 'POST', headers: mutationHeaders(), body: JSON.stringify(input),
  });
}

export async function updateMirror(repository: string, mirror: string, input: Partial<MirrorOptions>) {
  await requestJson(path(repository, mirror), {
    method: 'PATCH', headers: mutationHeaders(), body: JSON.stringify(input),
  });
}

export async function removeMirror(repository: string, mirror: string) {
  await requestJson(path(repository, mirror), { method: 'DELETE', headers: mutationHeaders() });
}

export async function scheduleMirror(repository: string, mirror: string) {
  await requestJson(`${path(repository, mirror)}/run`, { method: 'POST', headers: mutationHeaders() });
}
