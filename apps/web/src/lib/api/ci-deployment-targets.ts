import { z } from 'zod';
import type { RepositoryBranch } from './branches';
import { mutationHeaders } from './csrf';
import { repositoryEndpoint } from './repository-endpoint';
import { requestErrorWithStatus, requestJson } from './request';

const nativeId = z.string().regex(/^[a-f0-9]{32}$/);
const target = z.object({
  id: z.uuid(), name: z.string(), branch_id: nativeId, job_name: z.string(),
  frozen: z.boolean(), generation: z.int().positive(),
});
export type DeploymentTarget = z.infer<typeof target>;
const listing = z.object({ items: z.array(target).max(32), can_edit: z.boolean() });
export type DeploymentTargets = z.infer<typeof listing>;

const endpoint = (repo: string, id?: string) => repositoryEndpoint(repo, `ci-deployment-targets${id ? `/${encodeURIComponent(id)}` : ''}`);

export async function listDeploymentTargets(repo: string, signal?: AbortSignal): Promise<DeploymentTargets> {
  return listing.parse(await requestJson(endpoint(repo), { cache: 'no-store', signal, createError: requestErrorWithStatus }));
}

export async function createDeploymentTarget(repo: string, name: string, branch: RepositoryBranch, job: string, signal?: AbortSignal): Promise<DeploymentTarget> {
  const created = target.parse(await requestJson(endpoint(repo), {
    method: 'POST', cache: 'no-store', headers: mutationHeaders(), signal, createError: requestErrorWithStatus,
    body: JSON.stringify({ name, branch_id: branch.id, revision: branch.revision, job_name: job }),
  }));
  if (created.branch_id !== branch.id || created.job_name !== job) throw new Error('SourceLab returned a different deployment target.');
  return created;
}

export async function changeDeploymentTarget(repo: string, row: DeploymentTarget, frozen: boolean, signal?: AbortSignal): Promise<DeploymentTarget> {
  const updated = target.parse(await requestJson(endpoint(repo, row.id), {
    method: 'PATCH', cache: 'no-store', headers: mutationHeaders(), signal, createError: requestErrorWithStatus,
    body: JSON.stringify({ frozen, generation: row.generation }),
  }));
  if (updated.id !== row.id || updated.branch_id !== row.branch_id || updated.job_name !== row.job_name || updated.frozen !== frozen) {
    throw new Error('SourceLab returned a different deployment target state.');
  }
  return updated;
}
