import { z } from 'zod';

import { requestJson } from './request';

const auditItem = z.object({
  id: z.uuid(),
  action: z.string().min(1),
  actor_id: z.uuid(),
  actor_kind: z.enum(['user', 'bot']).default('user'),
  issue_id: z.uuid().optional(),
  label_id: z.uuid().optional(),
  actor: z.string(),
  occurred_at: z.iso.datetime(),
});
const auditPage = z.object({
  items: z.array(auditItem),
  next_offset: z.int().nonnegative().nullable(),
});

export type RepositoryAuditPage = z.infer<typeof auditPage>;

export async function fetchRepositoryAudit(
  repositoryId: string,
  offset: number,
  signal: AbortSignal,
): Promise<RepositoryAuditPage> {
  const payload = await requestJson(
    `/api/v1/repos/${encodeURIComponent(repositoryId)}/audit-log?offset=${offset}`,
    { cache: 'no-store', signal },
  );
  return auditPage.parse(payload);
}
