import { addCodeBranch } from '../repositories/public-code';
import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { repositoryEndpoint, withQuery } from './repository-endpoint';
import { requestErrorWithStatus, requestJson, requestResponse } from './request';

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
  push_updates: z.boolean().optional(),
  unborn: z.boolean().optional(),
});

export const fetchRepositoryBranches = async (repoId: string) =>
  z.object({ branches: z.array(repositoryBranchSchema), push_updates: z.boolean().optional() }).parse(
    await requestJson(repositoryEndpoint(repoId, 'branches'), { cache: 'no-store' }),
  );

export const fetchBranchCatalog = async (
  repoId: string, include = '', signal?: AbortSignal, codeBranch?: string,
) => {
  const params = new URLSearchParams();
  if (include) params.set('include', include);
  addCodeBranch(params, codeBranch);
  return branchCatalogSchema.parse(await requestJson(
    withQuery(repositoryEndpoint(repoId, 'branch-catalog'), params),
    { cache: 'no-store', signal, createError: requestErrorWithStatus },
  ));
};

const branchUpdateSchema = z.object({ cursor: z.uuid(), branch: repositoryBranchSchema });

export const waitForBranchUpdate = async (
  repoId: string, branchId: string, cursor: string, signal: AbortSignal,
) => {
  const query = new URLSearchParams();
  if (cursor) query.set('cursor', cursor);
  const response = await requestResponse(
    withQuery(repositoryEndpoint(repoId, `branches/${encodeURIComponent(branchId)}/updates`), query),
    { cache: 'no-store', signal },
  );
  if (response.status === 204) return { kind: 'idle' } as const;
  if (response.status === 429) return { kind: 'busy' } as const;
  if ([401, 403, 404, 410].includes(response.status)) return { kind: 'unavailable' } as const;
  if (!response.ok) throw new Error('Could not watch for native branch updates');
  return { kind: 'update', ...branchUpdateSchema.parse(await response.json()) } as const;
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
