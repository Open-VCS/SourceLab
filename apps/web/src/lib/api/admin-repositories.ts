import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestErrorWithStatus, requestJson } from './request';

const rowSchema = z.object({
  id: z.uuid(),
  slug: z.string(),
  owner: z.string(),
  project: z.string(),
  team: z.string(),
  visibility: z.string(),
  state: z.string(),
  archived: z.boolean(),
  issues_enabled: z.boolean().optional(),
});
const pageSchema = z.object({ items: z.array(rowSchema), next_after: z.string().nullable() });

export type AdminRepository = z.infer<typeof rowSchema>;
export type InventoryFilters = {
  q: string; team_id?: string; visibility: '' | 'public' | 'private'; state: '' | 'active' | 'archived' | 'unavailable';
};

export async function repositoryInventory(filters: InventoryFilters, after?: string, signal?: AbortSignal) {
  const query = new URLSearchParams();
  for (const [key, value] of Object.entries(filters)) if (value) query.set(key, value);
  if (after) query.set('after', after);
  return pageSchema.parse(await requestJson(`/api/v1/admin/repositories?${query}`, { cache: 'no-store', signal, createError: requestErrorWithStatus }));
}

export async function setInventoryRepositoryArchived(id: string, archived: boolean) {
  await requestJson(`/api/v1/admin/repositories/${encodeURIComponent(id)}/archived`, {
    method: 'PUT', headers: mutationHeaders(), cache: 'no-store', createError: requestErrorWithStatus, body: JSON.stringify({ archived }),
  });
}

export async function moderateInventoryIssue(repoID: string, issueID: string, action: 'close' | 'delete') {
  const path = `/api/v1/admin/repositories/${encodeURIComponent(repoID)}/issues/${encodeURIComponent(issueID)}`;
  await requestJson(action === 'close' ? `${path}/close` : path, {
    method: action === 'close' ? 'POST' : 'DELETE',
    headers: mutationHeaders(), cache: 'no-store', createError: requestErrorWithStatus,
    fallbackMessage: 'Could not change the issue. Check the UUID and repository, then try again.',
  });
}
