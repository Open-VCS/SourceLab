import { z } from 'zod';
import { mutationHeaders } from './csrf';
import type { RepositoryBranch } from './lore';
import { requestJson } from './request';
import { repositoryEndpoint, withQuery } from './repository-endpoint';

const branchActionsSchema = z.object({
  counts: z.object({ behind: z.int().nonnegative(), ahead: z.int().nonnegative() }).nullable(),
  protected: z.boolean().nullable(),
});
export type BranchActions = z.infer<typeof branchActionsSchema>;

const route = (repositoryId: string, branchId: string) =>
  repositoryEndpoint(repositoryId, `branches/${encodeURIComponent(branchId)}`);

type FetchBranchActionsOptions = {
  repositoryId: string;
  branch: RepositoryBranch;
  base?: RepositoryBranch;
  signal: AbortSignal;
};
type SetNativeBranchProtectionOptions = {
  repositoryId: string;
  branch: RepositoryBranch;
  current: boolean;
  protectedState: boolean;
};

export async function fetchBranchActions({ repositoryId, branch, base, signal }: FetchBranchActionsOptions): Promise<BranchActions> {
  const params = new URLSearchParams({ revision: branch.revision });
  if (base && base.id !== branch.id) {
    params.set('base', base.revision);
    params.set('base_branch', base.id);
  }
  return branchActionsSchema.parse(await requestJson(
    withQuery(`${route(repositoryId, branch.id)}/actions`, params), { cache: 'no-store', signal },
  ));
}

export async function archiveRepositoryBranch(
  repositoryId: string,
  branch: Pick<RepositoryBranch, 'id' | 'revision'>,
): Promise<void> {
  await requestJson(`${route(repositoryId, branch.id)}/archive`, {
    method: 'POST',
    headers: mutationHeaders(),
    body: JSON.stringify({ revision: branch.revision }),
  });
}

// Hand the attachment to the browser download manager, not a JS Blob.
export function branchZipHref(repositoryId: string, branch: Pick<RepositoryBranch, 'id' | 'revision'>): string {
  return `${route(repositoryId, branch.id)}/snapshot?${new URLSearchParams({ revision: branch.revision })}`;
}

export async function setNativeBranchProtection({ repositoryId, branch, current, protectedState }: SetNativeBranchProtectionOptions): Promise<boolean> {
  const result = z.object({ protected: z.boolean() }).parse(await requestJson(
    `${route(repositoryId, branch.id)}/protection`, {
      method: 'PUT',
      headers: mutationHeaders(),
      cache: 'no-store',
      body: JSON.stringify({
        revision: branch.revision,
        expected_protected: current,
        protected: protectedState,
        confirm_unprotect: !protectedState,
      }),
    },
  ));
  return result.protected;
}
