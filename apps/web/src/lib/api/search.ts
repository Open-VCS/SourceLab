import { z } from 'zod';

import { listPageSchema } from './list-page';
import { repositoryResponseSchema } from './repos';
import { requestErrorWithStatus, requestJson } from './request';

export const repositorySearchResponseSchema = z.array(repositoryResponseSchema);
export const repositorySearchQuerySchema = z
  .string()
  .trim()
  .min(1, 'Enter a search term')
  .max(100, 'Search terms must be at most 100 characters');
export const repositorySearchLimitSchema = z.number().int().min(1).max(50);
export const repositorySearchOffsetSchema = z.number().int().min(0).max(500);

export type RepositorySearchResponse = z.infer<
  typeof repositorySearchResponseSchema
>;

export interface RepositorySearchOptions {
  readonly q: string;
  readonly limit?: number;
  readonly offset?: number;
}

export const fetchRepositorySearch = async (
  options: RepositorySearchOptions,
): Promise<RepositorySearchResponse> => {
  const query = repositorySearchQuerySchema.parse(options.q);
  const limit = repositorySearchLimitSchema.parse(options.limit ?? 20);
  const offset = repositorySearchOffsetSchema.parse(options.offset ?? 0);
  const params = new URLSearchParams({
    q: query,
    limit: String(limit),
    offset: String(offset),
  });
  const payload = await requestJson(
    `/api/v1/search/repositories?${params.toString()}`,
  );
  return repositorySearchResponseSchema.parse(payload);
};

export type WorkSearchKind = 'issue' | 'pull';

const workSearchItemSchema = z.object({
  id: z.uuid(),
  number: z.int().positive().optional(),
  title: z.string(),
  state: z.string(),
  draft: z.boolean().optional(),
  repository: z.string(),
  href: z.string().regex(/^\/[^/]+\/[^/]+\/(issues|pulls)\/[^/]+$/),
});
const workSearchResponseSchema = listPageSchema(workSearchItemSchema);
export type WorkSearchResponse = z.infer<typeof workSearchResponseSchema>;

export async function fetchWorkSearch(
  kind: WorkSearchKind, q: string, page: number, signal?: AbortSignal,
): Promise<WorkSearchResponse> {
  const params = new URLSearchParams({ kind, q: repositorySearchQuerySchema.parse(q), page: String(page) });
  const payload = await requestJson(`/api/v1/search/work?${params}`, { cache: 'no-store', signal, createError: requestErrorWithStatus });
  return workSearchResponseSchema.parse(payload);
}
