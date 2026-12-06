import { z } from 'zod';

import { repositoryResponseSchema } from './repos';
import { requestJson } from './request';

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
