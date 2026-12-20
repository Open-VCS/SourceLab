import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const tag = z.string().regex(/^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$/);
export const runnerTagsSchema = z.array(tag).max(32).refine((tags) => new Set(tags).size === tags.length);
export function parseRunnerTags(input: string) {
  const tags = input.trim() ? input.split(',').map((value) => value.trim()) : [];
  if (!runnerTagsSchema.safeParse(tags).success) {
    throw new Error('Use up to 32 unique, comma-separated tags. Each tag is 1–64 characters, starts with a letter or digit, and can contain letters, digits, dots, hyphens or underscores.');
  }
  return tags;
}

export const runnerExecutor = z.enum(['docker', 'kubernetes']);
export type RunnerExecutor = z.infer<typeof runnerExecutor>;
export const executorLabels = { docker: 'Docker', kubernetes: 'Kubernetes' } satisfies Record<RunnerExecutor, string>;

const runner = z.object({
  id: z.uuid(), scope: z.enum(['instance', 'access_group', 'repository']), scope_id: z.union([z.literal(''), z.uuid()]),
  name: z.string().min(1).max(80), executor: runnerExecutor, os: z.literal('linux'),
  arch: z.enum(['amd64', 'arm64']), tags: runnerTagsSchema, run_untagged: z.boolean(),
  registration_blocked: z.boolean().optional(),
  expires_at: z.number().int().min(0).max(253402300799),
}).refine((value) => value.executor !== 'kubernetes' || value.arch === 'amd64');
const registration = runner.safeExtend({ token: z.string().startsWith('sl_shared_runner_').max(256) });
export type SharedRunner = z.infer<typeof runner>;
export type RegisteredSharedRunner = z.infer<typeof registration>;
export type RunnerScope = { kind: 'instance' }
  | { kind: 'access_group'; teamId: string; accessGroupId: string }
  | { kind: 'repository'; repositoryId: string };
type RunnerRequest = {
  name: string; expires_in_days: number; executor: RunnerExecutor; os: 'linux';
  arch: SharedRunner['arch']; tags: string[]; run_untagged: boolean;
};

const repo = (id: string) => `/api/v1/repos/${encodeURIComponent(id)}`;
function runnerPath(scope: RunnerScope) {
  switch (scope.kind) {
    case 'instance': return '/api/v1/admin/ci-shared-runners';
    case 'access_group': return `/api/v1/teams/${encodeURIComponent(scope.teamId)}/access-groups/${encodeURIComponent(scope.accessGroupId)}/ci-shared-runners`;
    case 'repository': return `${repo(scope.repositoryId)}/ci-shared-runners`;
  }
}

function scoped<T extends SharedRunner>(scope: RunnerScope, row: T): T {
  const id = scope.kind === 'instance' ? '' : scope.kind === 'access_group' ? scope.accessGroupId : scope.repositoryId;
  if (scope.kind !== row.scope || id !== row.scope_id) throw new Error('The response did not match this runner scope.');
  return row;
}

const options = (signal?: AbortSignal) => ({ cache: 'no-store' as const, signal, errorLabel: 'Runner API' });
const write = (signal?: AbortSignal) => ({ ...options(signal), headers: mutationHeaders() });

export async function fetchSharedRunners(scope: RunnerScope, signal?: AbortSignal) {
  return z.array(runner).parse(await requestJson(runnerPath(scope), options(signal))).map((row) => scoped(scope, row));
}
export async function registerSharedRunner(scope: RunnerScope, input: RunnerRequest, signal?: AbortSignal) {
  return scoped(scope, registration.parse(await requestJson(runnerPath(scope), {
    ...write(signal), method: 'POST', body: JSON.stringify(input),
  })));
}
export async function revokeSharedRunner(scope: RunnerScope, id: string, signal?: AbortSignal) {
  await requestJson(`${runnerPath(scope)}/${encodeURIComponent(id)}`, { ...write(signal), method: 'DELETE' });
}
const grantScope = z.discriminatedUnion('scope', [
  z.object({ scope: z.literal('instance'), scope_id: z.literal(''), id: z.uuid(), active: z.boolean() }),
  z.object({ scope: z.literal('access_group'), scope_id: z.uuid(), id: z.uuid(), active: z.boolean() }),
]);
const grants = z.object({
  grants: z.array(grantScope), available_access_groups: z.array(z.object({ id: z.uuid(), name: z.string(), team_id: z.uuid() })),
});
export type RunnerGrants = z.infer<typeof grants>;
export type RunnerGrant = z.infer<typeof grantScope>;
const grantsPath = (id: string) => `${repo(id)}/ci-shared-runner-grants`;
export async function fetchRunnerGrants(id: string, signal?: AbortSignal) {
  return grants.parse(await requestJson(grantsPath(id), options(signal)));
}
export async function addRunnerGrant(id: string, scope: RunnerGrant['scope'], scopeId: string, signal?: AbortSignal) {
  const result = grantScope.parse(await requestJson(grantsPath(id), {
    ...write(signal), method: 'POST', body: JSON.stringify({ scope, scope_id: scopeId }),
  }));
  if (result.scope !== scope || result.scope_id !== scopeId) throw new Error('The response did not match this runner grant.');
  return result;
}
export async function deleteRunnerGrant(id: string, grantId: string, signal?: AbortSignal) {
  await requestJson(`${grantsPath(id)}/${encodeURIComponent(grantId)}`, { ...write(signal), method: 'DELETE' });
}
