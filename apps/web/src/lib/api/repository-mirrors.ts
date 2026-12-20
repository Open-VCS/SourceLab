import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const directionSchema = z.enum(['pull', 'push', 'two_way']);
const peerKind = z.enum(['git', 'lore']);
const peerSchema = z.object({
  id: z.string().min(1),
  label: z.string().min(1),
  kind: peerKind,
  branch: z.string(),
  managed: z.boolean().optional(),
  unavailable: z.boolean().optional(),
});
const timestamp = z.union([z.number().int(), z.string()]).nullish();
const mirrorSchema = z.object({
  id: z.string().min(1),
  local_branch: z.string().min(1),
  peer_ref: z.string().min(1),
  peer_branch: z.string().min(1),
  direction: directionSchema,
  overwrite: z.boolean(),
  replay: z.boolean().default(false),
  interval_minutes: z.number().int().positive(),
  enabled: z.boolean(),
  status: z.string(),
  last_run: timestamp,
  next_due: timestamp,
  review_id: z.string().nullish(),
  review_pending: z.boolean().optional(),
  running: z.boolean(),
});
const listingSchema = z.object({
  available: z.boolean().default(true),
  instance_paused: z.boolean().default(false),
  team_paused: z.boolean().default(false),
  repository_paused: z.boolean().default(false),
  can_change_policy: z.boolean().optional(),
  can_manage_peers: z.boolean().default(false),
  can_add_lore_peer: z.boolean().default(false),
  commit_replay_allowed: z.boolean().default(false),
  peers: z.array(peerSchema),
  mirrors: z.array(mirrorSchema),
});

export type Mirror = z.infer<typeof mirrorSchema>;
export type MirrorPolicy = 'inherit' | 'paused';
export type MirrorDirection = z.infer<typeof directionSchema>;
export type MirrorListing = z.infer<typeof listingSchema>;
export type MirrorOptions = Pick<Mirror, 'direction' | 'overwrite' | 'interval_minutes' | 'enabled'> & { replay?: boolean };
type MirrorCreate = MirrorOptions & Pick<Mirror, 'local_branch' | 'peer_ref'> & { peer_branch?: string };

const path = (repository: string, mirror?: string) =>
  `/api/v1/repos/${encodeURIComponent(repository)}/mirrors${mirror ? `/${encodeURIComponent(mirror)}` : ''}`;

export async function listMirrors(repository: string, signal?: AbortSignal) {
  return listingSchema.parse(await requestJson(path(repository), { cache: 'no-store', signal }));
}

export async function updateMirrorPolicy(repository: string, policy: MirrorPolicy) {
  await requestJson(`${path(repository)}/policy`, {
    method: 'PUT', headers: mutationHeaders(), body: JSON.stringify({ policy }),
  });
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

export type MirrorPeer = z.infer<typeof peerSchema>;
export type MirrorPeerKind = z.infer<typeof peerKind>;
type MirrorPeerCreate = Pick<MirrorPeer, 'label' | 'kind' | 'branch'> & {
  url: string;
  native_id?: string;
  username?: string;
  secret?: string;
  lfs_allowed_origins?: string[];
};

export async function createMirrorPeer(repository: string, input: MirrorPeerCreate) {
  return peerSchema.parse(await requestJson(`${path(repository)}/peers`, {
    method: 'POST', headers: mutationHeaders(), body: JSON.stringify(input),
  }));
}

export async function removeMirrorPeer(repository: string, peer: string) {
  await requestJson(`${path(repository)}/peers/${encodeURIComponent(peer)}`, {
    method: 'DELETE', headers: mutationHeaders(),
  });
}
