import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const listing = z.object({ reviewed: z.array(z.string()), can_mark: z.boolean() });
const changed = z.object({ path: z.string(), reviewed: z.boolean() });
const endpoint = (pullId: string) => `/api/v1/user/work/pulls/${encodeURIComponent(pullId)}/reviewed-files`;

export async function fetchReviewedFiles(pullId: string, base: string, head: string) {
  const query = new URLSearchParams({ base_revision: base, head_revision: head });
  return listing.parse(await requestJson(`${endpoint(pullId)}?${query}`, { cache: 'no-store' }));
}

export async function setFileReviewed(pullId: string, base: string, head: string, path: string, reviewed: boolean) {
  return changed.parse(await requestJson(endpoint(pullId), {
    method: 'PUT', headers: mutationHeaders(), body: JSON.stringify({ base_revision: base, head_revision: head, path, reviewed }),
  }));
}
