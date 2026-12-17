import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { relatedIssueSchema } from './issue-relationship';
import { requestErrorWithStatus, requestJson } from './request';

const dependenciesSchema = z.object({
  blocked_by: z.array(relatedIssueSchema),
  blocks: z.array(relatedIssueSchema),
  can_edit: z.boolean(),
  limit: z.int().positive(),
});

export type IssueDependencies = z.infer<typeof dependenciesSchema>;
export type DependencyDirection = 'blocked_by' | 'blocks';

const path = (repository: string, issue: string) =>
  `/api/v1/repos/${encodeURIComponent(repository)}/issues/${encodeURIComponent(issue)}/dependencies`;

export async function getIssueDependencies(repository: string, issue: string, signal?: AbortSignal): Promise<IssueDependencies> {
  return dependenciesSchema.parse(await requestJson(path(repository, issue), {
    errorLabel: 'Issue dependencies API', createError: requestErrorWithStatus, cache: 'no-store', signal,
  }));
}

export async function changeIssueDependency(repository: string, issue: string, direction: DependencyDirection,
  related: string, attach: boolean, signal?: AbortSignal): Promise<void> {
  await requestJson(`${path(repository, issue)}/${direction}/${encodeURIComponent(related)}`, {
    method: attach ? 'POST' : 'DELETE',
    headers: mutationHeaders(), errorLabel: 'Issue dependencies API', createError: requestErrorWithStatus, signal,
  });
}
