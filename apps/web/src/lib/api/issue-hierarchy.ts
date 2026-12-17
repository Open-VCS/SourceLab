import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestErrorWithStatus, requestJson } from './request';
import { workNumberSchema } from './work-number';

const relatedIssueSchema = z.object({
  id: z.uuid(),
  number: workNumberSchema,
  title: z.string().min(1),
  state: z.enum(['open', 'closed']),
});

const hierarchySchema = z.object({
  parent: relatedIssueSchema.nullable(),
  children: z.array(relatedIssueSchema),
  can_edit: z.boolean(),
  limit: z.int().positive(),
});

export type RelatedIssue = z.infer<typeof relatedIssueSchema>;
export type IssueHierarchy = z.infer<typeof hierarchySchema>;

const path = (repository: string, issue: string) =>
  `/api/v1/repos/${encodeURIComponent(repository)}/issues/${encodeURIComponent(issue)}/sub-issues`;

export async function getIssueHierarchy(repository: string, issue: string, signal?: AbortSignal): Promise<IssueHierarchy> {
  return hierarchySchema.parse(await requestJson(path(repository, issue), {
    errorLabel: 'Issue relationships API', createError: requestErrorWithStatus, cache: 'no-store', signal,
  }));
}

export async function changeSubIssue(repository: string, parent: string, child: string, attach: boolean, signal?: AbortSignal): Promise<void> {
  await requestJson(`${path(repository, parent)}/${encodeURIComponent(child)}`, {
    method: attach ? 'PUT' : 'DELETE',
    headers: mutationHeaders(), errorLabel: 'Issue relationships API', createError: requestErrorWithStatus, signal,
  });
}
