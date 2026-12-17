import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { relatedIssueSchema } from './issue-relationship';
import { listPageSchema } from './list-page';
import { requestErrorWithStatus, requestJson } from './request';

const issueDuplicatesSchema = z.object({
  canonical: relatedIssueSchema.nullable(),
  duplicates: listPageSchema(relatedIssueSchema),
  can_edit: z.boolean(),
});

export type IssueDuplicates = z.infer<typeof issueDuplicatesSchema>;

const path = (repository: string, issue: string) =>
  `/api/v1/repos/${encodeURIComponent(repository)}/issues/${encodeURIComponent(issue)}/duplicates`;

export async function getIssueDuplicates(repository: string, issue: string, page: number, signal?: AbortSignal): Promise<IssueDuplicates> {
  return issueDuplicatesSchema.parse(await requestJson(`${path(repository, issue)}?page=${page}`, {
    errorLabel: 'Issue duplicates API', createError: requestErrorWithStatus, cache: 'no-store', signal,
  }));
}

export async function changeIssueDuplicate(repository: string, duplicate: string, canonical: string,
  attach: boolean, signal?: AbortSignal): Promise<void> {
  await requestJson(`${path(repository, duplicate)}/${encodeURIComponent(canonical)}`, {
    method: attach ? 'PUT' : 'DELETE',
    headers: mutationHeaders(), errorLabel: 'Issue duplicates API', createError: requestErrorWithStatus, signal,
  });
}
