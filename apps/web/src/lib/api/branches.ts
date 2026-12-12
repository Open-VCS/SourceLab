import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { repositoryEndpoint, withQuery } from './repository-endpoint';
import { requestJson } from './request';

export const repositoryBranchSchema = z.object({
  id: z.string().min(1),
  name: z.string().min(1),
  category: z.string(),
  revision: z.string().regex(/^[a-f\d]{64}$/i),
  current: z.boolean(),
  created_at: z.string().optional(),
});

export type RepositoryBranch = z.infer<typeof repositoryBranchSchema>;

const branchCatalogSchema = z.object({
  branches: z.array(repositoryBranchSchema),
  default_id: z.string(),
  can_publish: z.boolean(),
});

export const fetchRepositoryBranches = async (repoId: string) =>
  z.object({ branches: z.array(repositoryBranchSchema) }).parse(
    await requestJson(repositoryEndpoint(repoId, 'branches'), { cache: 'no-store' }),
  );

export const fetchBranchCatalog = async (repoId: string, include = '', signal?: AbortSignal) => {
  const params = new URLSearchParams();
  if (include) params.set('include', include);
  return branchCatalogSchema.parse(await requestJson(
    withQuery(repositoryEndpoint(repoId, 'branch-catalog'), params),
    { cache: 'no-store', signal },
  ));
};

const branchTipSchema = z.object({ revision: z.string(), summary: z.string(), committed_at: z.string() });

export type BranchTip = z.infer<typeof branchTipSchema>;

export const fetchBranchTip = async (repoId: string, branch: RepositoryBranch, signal: AbortSignal) => {
  const params = new URLSearchParams({ revision: branch.revision });
  return branchTipSchema.parse(await requestJson(
    withQuery(
      repositoryEndpoint(repoId, `branches/${encodeURIComponent(branch.id)}/tip`),
      params,
    ),
    { cache: 'no-store', signal },
  ));
};

export const publishRepositoryBranch = async (
  repoId: string,
  name: string,
  from: RepositoryBranch,
) => repositoryBranchSchema.parse(await requestJson(repositoryEndpoint(repoId, 'branches'), {
  method: 'POST',
  headers: mutationHeaders(),
  body: JSON.stringify({ name, from: from.id, revision: from.revision }),
}));
