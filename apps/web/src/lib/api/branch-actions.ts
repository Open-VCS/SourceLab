import { z } from 'zod';
import { mutationHeaders } from './csrf';
import type { RepositoryBranch } from './lore';
import { requestJson } from './request';

const branchActionsSchema = z.object({
  counts: z.object({ behind: z.int().nonnegative(), ahead: z.int().nonnegative() }).nullable(),
  protected: z.boolean().nullable(),
});
export type BranchActions = z.infer<typeof branchActionsSchema>;

const route = (repositoryId: string, branchId: string) =>
  `/api/v1/repos/${encodeURIComponent(repositoryId)}/branches/${encodeURIComponent(branchId)}`;

export async function fetchBranchActions(
  repositoryId: string,
  branch: RepositoryBranch,
  base: RepositoryBranch | undefined,
  signal: AbortSignal,
): Promise<BranchActions> {
  const params = new URLSearchParams({ revision: branch.revision });
  if (base && base.id !== branch.id) {
    params.set('base', base.revision);
    params.set('base_branch', base.id);
  }
  return branchActionsSchema.parse(await requestJson(
    `${route(repositoryId, branch.id)}/actions?${params}`, { cache: 'no-store', signal },
  ));
}

export async function archiveRepositoryBranch(repositoryId: string, branch: RepositoryBranch): Promise<void> {
  await requestJson(`${route(repositoryId, branch.id)}/archive`, {
    method: 'POST',
    headers: mutationHeaders(),
    body: JSON.stringify({ revision: branch.revision }),
  });
}

export async function downloadBranchZip(repositoryId: string, branch: RepositoryBranch): Promise<Blob> {
  const params = new URLSearchParams({ revision: branch.revision });
  const response = z.instanceof(Response).parse(await requestJson(
    `${route(repositoryId, branch.id)}/snapshot?${params}`, { cache: 'no-store', rawResponse: true },
  ));
  if (!response.ok) {
    const body = z.object({ error: z.string() }).safeParse(await response.json().catch(() => null));
    throw new Error(body.success ? body.data.error : `Snapshot download failed (${response.status}).`);
  }
  if (response.headers.get('Content-Type') !== 'application/zip') {
    throw new Error('SourceLab did not return a ZIP snapshot.');
  }
  return response.blob();
}

export async function setNativeBranchProtection(
  repositoryId: string,
  branch: RepositoryBranch,
  current: boolean,
  protectedState: boolean,
): Promise<boolean> {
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
