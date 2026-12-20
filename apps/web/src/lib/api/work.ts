import { z } from 'zod';

import { mutationHeaders } from './csrf';
import { requestErrorWithStatus, requestJson } from './request';
import { workNumberSchema } from './work-number';

const endpoint = '/api/v1/user/work';
const internalPath = z.string().refine((value) => /^\/(?![\\/])/.test(value));
const itemBase = z.object({
  id: z.string().min(1),
  kind: z.string().min(1),
  title: z.string().min(1),
  repository: z.string(),
  occurred_at: z.string().min(1),
  href: internalPath,
});
const workItem = itemBase.extend({ number: workNumberSchema, state: z.string(), draft: z.boolean().optional() });
const workActivity = itemBase.extend({ actor: z.string() });
const workAccess = itemBase.extend({
  repository_id: z.string().min(1),
  starred: z.boolean(),
});
const workPerson = z.object({ id: z.string().min(1), username: z.string().min(1), pending: z.boolean().optional() });
export type WorkPerson = z.infer<typeof workPerson>;
export type WorkPersonRole = 'assignee' | 'reviewer';

const pullDetail = workItem.extend({
  can_manage_people: z.boolean(),
  can_change_state: z.boolean().optional(),
  can_change_draft: z.boolean().optional(),
  can_merge: z.boolean().optional(),
  can_delete_source_branch: z.boolean().optional(),
  can_delete: z.boolean().optional(),
  delete_blocked_reason: z.string().optional(),
  merged_revision: z.string().min(1).optional(),
  assignees: z.array(workPerson),
  reviewers: z.array(workPerson),
  description: z.string(),
  base_revision: z.string().optional(),
  head_revision: z.string().optional(),
  source_branch: z.string(),
  source_branch_id: z.string().min(1).optional(),
  target_branch: z.string(),
  repository_href: internalPath,
  repository_id: z.string().min(1),
});
const pagination = { next_offset: z.int().nonnegative().nullable() };
const workItemsPage = z.object({
  items: z.array(workItem),
  counts: z.record(z.string(), z.int().nonnegative()),
  ...pagination,
});
const activityPage = z.object({
  items: z.array(workActivity),
  ...pagination,
});
const accessPage = z.object({
  items: z.array(workAccess),
  ...pagination,
});

export type WorkItem = z.infer<typeof workItem>;
export type WorkActivity = z.infer<typeof workActivity>;
export type WorkAccess = z.infer<typeof workAccess>;
export type WorkPullDetail = z.infer<typeof pullDetail>;
export type WorkItemFilter =
  | 'attention'
  | 'assigned_issues'
  | 'created_pulls'
  | 'all_issues'
  | 'all_pulls'
  | 'assigned_pulls'
  | 'review_requested';
export type WorkActivityScope = 'all' | 'mine' | 'repositories' | 'starred';
export type WorkActivityKind = 'all' | 'revisions' | 'pulls' | 'issues' | 'comments' | 'reviews' | 'repositories';
export type WorkAccessFilter = 'recent' | 'starred' | 'repositories';

export async function fetchWorkItems(filter: WorkItemFilter, offset = 0) {
  return workItemsPage.parse(
    await requestJson(`${endpoint}/items?${new URLSearchParams({ filter, offset: String(offset) })}`, {
      cache: 'no-store',
      errorLabel: 'Work queue API',
    }),
  );
}

export async function fetchWorkActivity(scope: WorkActivityScope, offset = 0, kind: WorkActivityKind = 'all') {
  return activityPage.parse(
    await requestJson(`${endpoint}/activity?${new URLSearchParams({ scope, offset: String(offset), kind })}`, {
      cache: 'no-store',
      errorLabel: 'Work activity API',
    }),
  );
}

export async function fetchWorkAccess(filter: WorkAccessFilter, offset = 0) {
  return accessPage.parse(
    await requestJson(`${endpoint}/access?${new URLSearchParams({ filter, offset: String(offset) })}`, {
      cache: 'no-store',
      errorLabel: 'Quick access API',
    }),
  );
}

const publicPull = pullDetail.pick({
  id: true, number: true, title: true, description: true, state: true, draft: true,
  occurred_at: true, source_branch: true, target_branch: true, base_revision: true, head_revision: true,
});

export async function fetchPublicPull(repo: string, repositoryHref: string, id: string): Promise<WorkPullDetail> {
  const row = publicPull.parse(await requestJson(`/api/v1/public/repositories/${encodeURIComponent(repo)}/pulls/${encodeURIComponent(id)}`, {
    cache: 'no-store', errorLabel: 'Repository pull request API',
  }));
  return { ...row, kind: 'pull', repository: repositoryHref.slice(1), repository_id: repo,
    repository_href: repositoryHref, href: `${repositoryHref}/pulls/${encodeURIComponent(id)}`,
    can_manage_people: false, assignees: [], reviewers: [] };
}

export async function fetchWorkPull(id: string): Promise<WorkPullDetail> {
  return pullDetail.parse(
    await requestJson(`${endpoint}/pulls/${encodeURIComponent(id)}`, {
      cache: 'no-store',
      errorLabel: 'Pull request API',
    }),
  );
}

const pullSourceObservation = z.object({
  state: z.enum(['current', 'moved', 'unavailable', 'not_applicable']),
  head_revision: z.string().optional(),
});
export type PullSourceObservation = z.infer<typeof pullSourceObservation>;

export async function observePullSource(
  repositoryId: string,
  pullId: string,
  signal: AbortSignal,
): Promise<PullSourceObservation> {
  return pullSourceObservation.parse(await requestJson(
    `/api/v1/repos/${encodeURIComponent(repositoryId)}/pulls/${encodeURIComponent(pullId)}/source-status`,
    { signal, cache: 'no-store', errorLabel: 'Pull request source status' },
  ));
}

const pullMergeChecklistItem = z.object({
  key: z.enum(['pull_state', 'source_revision', 'target_revision', 'approvals', 'change_requests', 'review_discussions', 'required_revision_checks', 'code_owner_approval', 'previous_attempt', 'native_conflicts']),
  status: z.enum(['passed', 'failed', 'unavailable', 'not_checked', 'pending']),
  detail: z.string().min(1),
});
export type WorkPullMergeChecklistItem = z.infer<typeof pullMergeChecklistItem>;

const pullMergeStatus = z.object({
  state: z.enum(['ready', 'blocked', 'merged', 'pending']),
  checks: z.array(pullMergeChecklistItem).optional(),
  reason: z.string().optional(),
  revision: z.string().min(1).optional(),
  can_refresh_mirror: z.boolean().optional(),
  can_refresh_source: z.boolean().optional(),
  can_wait_for_required_checks: z.boolean().optional(),
  retain_source_branch: z.boolean().optional(),
  head_revision: z.string().min(1).optional(),
  source_branch_deleted: z.boolean().optional(),
  source_branch_delete_error: z.string().optional(),
});
export type WorkPullMergeStatus = z.infer<typeof pullMergeStatus>;

const pullMergePath = (repositoryId: string, pullId: string): string =>
  `/api/v1/repos/${encodeURIComponent(repositoryId)}/pulls/${encodeURIComponent(pullId)}/merge`;

const mergeJobEnvelope = z.object({
  enabled: z.boolean(),
  job: z.object({
    id: z.string().min(1),
    state: z.enum(['waiting_checks', 'queued', 'preparing', 'publishing', 'merged', 'cancelled', 'failed', 'indeterminate']),
    reason: z.string().optional(),
    revision: z.string().optional(),
    can_cancel: z.boolean(),
    delete_source_branch: z.boolean().optional(),
    source_branch_deleted: z.boolean().optional(),
    source_branch_delete_error: z.string().optional(),
  }).nullable(),
});
export type WorkPullMergeJob = z.infer<typeof mergeJobEnvelope>;

type MergeJobRequest =
  | { method: 'GET' }
  | { method: 'POST'; head_revision: string; base_revision: string; wait_for_required_checks?: true; delete_source_branch?: true }
  | { method: 'DELETE'; job_id: string };

export async function pullMergeJob(
  repositoryId: string,
  pullId: string,
  request: MergeJobRequest,
  signal: AbortSignal,
): Promise<WorkPullMergeJob> {
  const query = request.method === 'DELETE' ? `?job_id=${encodeURIComponent(request.job_id)}` : '';
  return mergeJobEnvelope.parse(await requestJson(`${pullMergePath(repositoryId, pullId)}-job${query}`, {
    method: request.method,
    signal,
    headers: request.method === 'GET' ? undefined : mutationHeaders(),
    body: request.method === 'POST'
      ? JSON.stringify({
          head_revision: request.head_revision,
          base_revision: request.base_revision,
          wait_for_required_checks: request.wait_for_required_checks,
          delete_source_branch: request.delete_source_branch,
        })
      : undefined,
    cache: 'no-store',
    errorLabel: 'Background merge status',
  }));
}

export function pullNativeCheckKey(pull: Pick<WorkPullDetail, 'repository_id' | 'id' | 'base_revision' | 'head_revision'>): string {
  return JSON.stringify([pull.repository_id, pull.id, pull.base_revision, pull.head_revision]);
}

export async function checkPullMerge(
  repositoryId: string,
  pullId: string,
  signal?: AbortSignal,
): Promise<WorkPullMergeStatus> {
  return pullMergeStatus.parse(
    await requestJson(pullMergePath(repositoryId, pullId), {
      signal,
      cache: 'no-store',
      errorLabel: 'Pull merge check',
      headers: { 'X-SourceLab-Merge-Checklist': '1' },
    }),
  );
}

export async function mergeWorkPull(
  repositoryId: string,
  pullId: string,
  headRevision: string,
  deleteSourceBranch = false,
): Promise<WorkPullMergeStatus> {
  return pullMergeStatus.parse(
    await requestJson(pullMergePath(repositoryId, pullId), {
      method: 'POST',
      headers: mutationHeaders(),
      body: JSON.stringify(deleteSourceBranch
        ? { head_revision: headRevision, delete_source_branch: true }
        : { head_revision: headRevision }),
      cache: 'no-store',
      errorLabel: 'Pull merge',
    }),
  );
}

export async function refreshPullSource(
  repositoryId: string,
  pullId: string,
  headRevision: string,
): Promise<{ head_revision: string }> {
  return z.object({ head_revision: z.string().regex(/^[0-9a-f]{64}$/i) }).parse(
    await requestJson(`/api/v1/repos/${encodeURIComponent(repositoryId)}/pulls/${encodeURIComponent(pullId)}/refresh-source`, {
      method: 'POST',
      headers: mutationHeaders(),
      body: JSON.stringify({ head_revision: headRevision }),
      cache: 'no-store',
      errorLabel: 'Pull request source refresh',
    }),
  );
}

export async function refreshMirrorResolution(
  repositoryId: string,
  pullId: string,
): Promise<WorkPullMergeStatus> {
  return pullMergeStatus.parse(
    await requestJson(`/api/v1/repos/${encodeURIComponent(repositoryId)}/pulls/${encodeURIComponent(pullId)}/refresh-mirror`, {
      method: 'POST',
      headers: mutationHeaders(),
      cache: 'no-store',
      errorLabel: 'Mirror resolution branch refresh',
    }),
  );
}

export async function recordWorkVisit(kind: 'repository' | 'issue' | 'pull', id: string): Promise<void> {
  await requestJson(`${endpoint}/recent`, {
    method: 'POST',
    headers: mutationHeaders(),
    body: JSON.stringify({ kind, id }),
    errorLabel: 'Recently viewed API',
  });
}

export async function setWorkStar(repositoryID: string, enabled: boolean): Promise<void> {
  await requestJson(`${endpoint}/stars/${encodeURIComponent(repositoryID)}`, {
    method: enabled ? 'PUT' : 'DELETE',
    headers: mutationHeaders(),
    errorLabel: 'Starred repositories API',
  });
}

const teamRepositoryArchive = z.enum(['all', 'active', 'archived']);
const directoryEntry = z.object({
  id: z.string().min(1),
  title: z.string().min(1),
  description: z.string(),
  context: z.string(),
  state: z.string(),
  href: internalPath,
  repository_id: z.string().optional(),
  due_date: z.string().optional(),
  issues_total: z.int().nonnegative().optional(),
  issues_closed: z.int().nonnegative().optional(),
  can_manage: z.boolean().optional(),
  archived: z.boolean().optional(),
});
const directoryPage = z.object({
  items: z.array(directoryEntry),
  archive_filter: teamRepositoryArchive.optional(),
  counts: z.object({ open: z.int().nonnegative(), closed: z.int().nonnegative(), all: z.int().nonnegative() }).optional(),
  ...pagination,
});
export type WorkDirectoryEntry = z.infer<typeof directoryEntry>;
export type WorkDirectory = 'teams' | 'team' | 'milestones' | 'milestone_repositories';
export type WorkMilestoneState = 'open' | 'closed' | 'all';
export type TeamRepositoryArchive = z.infer<typeof teamRepositoryArchive>;

export async function fetchWorkDirectory(view: WorkDirectory, id = '', offset = 0, options?: {
  state?: WorkMilestoneState; q?: string; archive?: TeamRepositoryArchive; signal?: AbortSignal;
}) {
  const query = new URLSearchParams({ view, id, offset: String(offset) });
  if (options?.state) query.set('state', options.state);
  if (options?.q) query.set('q', options.q);
  if (options?.archive && options.archive !== 'all') query.set('archive', options.archive);
  return directoryPage.parse(await requestJson(`${endpoint}/directory?${query}`, {
    cache: 'no-store',
    errorLabel: 'Work directory API',
    signal: options?.signal,
    createError: requestErrorWithStatus,
  }));
}

export async function findPullPeople(id: string, query: string): Promise<WorkPerson[]> {
  const parsed = z.object({ users: z.array(workPerson) }).parse(await requestJson(
    `${endpoint}/pulls/${encodeURIComponent(id)}/people?${new URLSearchParams({ q: query })}`,
    { cache: 'no-store', errorLabel: 'Pull request people API' },
  ));
  return parsed.users;
}

export async function findPinnedCodeOwners(id: string, base: string, head: string): Promise<{ configured: boolean; users: WorkPerson[] }> {
  return z.object({ configured: z.boolean(), users: z.array(workPerson).max(30) }).parse(await requestJson(
    `${endpoint}/pulls/${encodeURIComponent(id)}/people/code-owner-suggestions?${new URLSearchParams({ base_revision: base, head_revision: head })}`,
    { cache: 'no-store', errorLabel: 'Code Owner suggestions API' },
  ));
}

export async function requestCodeOwnerReviews(id: string, pin: { base: string; head: string }, reviewerIDs: string[]): Promise<number> {
  const result = z.object({ added: z.int().nonnegative().max(30) }).parse(await requestJson(
    `${endpoint}/pulls/${encodeURIComponent(id)}/people/code-owner-requests`,
    {
      method: 'POST', headers: mutationHeaders(),
      body: JSON.stringify({ base_revision: pin.base, head_revision: pin.head, reviewer_ids: reviewerIDs }),
      errorLabel: 'Code Owner review requests API',
    },
  ));
  return result.added;
}

export async function setPullPerson(id: string, role: WorkPersonRole, userID: string, enabled: boolean, pin?: { base: string; head: string }): Promise<void> {
  const query = enabled && pin ? `?${new URLSearchParams({ base_revision: pin.base, head_revision: pin.head })}` : '';
  await requestJson(`${endpoint}/pulls/${encodeURIComponent(id)}/people/${role}/${encodeURIComponent(userID)}${query}`, {
    method: enabled ? 'PUT' : 'DELETE',
    headers: mutationHeaders(),
    errorLabel: 'Pull request people API',
  });
}

const branch = z.object({
  id: z.string().min(1), name: z.string().min(1), category: z.string(), latest: z.string().min(1),
});
export type PullBranch = z.infer<typeof branch>;

export async function fetchPullBranches(repositoryID: string): Promise<PullBranch[]> {
  return z.array(branch).parse(await requestJson(
    `/api/v1/repos/${encodeURIComponent(repositoryID)}/pull-branches`,
    { cache: 'no-store', errorLabel: 'Lore branches API' },
  ));
}

export async function createPull(repositoryID: string, draft: {
  title: string;
  description: string;
  source: string;
  target: string;
  draft?: boolean;
  request_id?: string;
}) {
  return z.object({ id: z.string().min(1) }).parse(await requestJson(
    `/api/v1/repos/${encodeURIComponent(repositoryID)}/pulls`,
    { method: 'POST', headers: mutationHeaders(), body: JSON.stringify(draft), errorLabel: 'Pull request API' },
  ));
}

export async function setPullDraft(id: string, draft: boolean): Promise<void> {
  await requestJson(`${endpoint}/pulls/${encodeURIComponent(id)}/draft`, {
    method: 'PATCH', headers: mutationHeaders(), body: JSON.stringify({ draft }), errorLabel: 'Pull request readiness API',
  });
}

export type WorkTarget = 'repository' | 'issue' | 'pull';

export async function fetchWorkTodos(offset = 0) {
  const schema = accessPage.extend({ total: z.int().nonnegative() });
  return schema.parse(await requestJson(`${endpoint}/todos?offset=${offset}`, {
    cache: 'no-store',
    errorLabel: 'To-do API',
  }));
}

export async function setWorkTodo(kind: string, id: string, enabled: boolean): Promise<void> {
  const route = enabled ? '/todos' : `/todos/${encodeURIComponent(kind)}/${encodeURIComponent(id)}`;
  await requestJson(`${endpoint}${route}`, {
    method: enabled ? 'POST' : 'DELETE',
    headers: mutationHeaders(),
    body: enabled ? JSON.stringify({ kind, id }) : undefined,
    errorLabel: 'To-do API',
  });
}

const discussionKind = z.enum(['comment', 'review']);
const discussionVerdict = z.enum(['comment', 'approve', 'request_changes']);
const discussionEvent = z.object({
  id: z.string().min(1),
  author_id: z.string().optional(),
  author: z.string(),
  body: z.string(),
  kind: discussionKind,
  verdict: discussionVerdict,
  occurred_at: z.string().min(1),
});

const preparedOwnerPin = z.object({
  base_revision: z.string().length(64),
  head_revision: z.string().length(64),
  merge_revision: z.string().length(64),
});
export type PreparedOwnerPin = z.infer<typeof preparedOwnerPin>;
const discussionPage = z.object({
  items: z.array(discussionEvent),
  ...pagination,
  can_comment: z.boolean(),
  can_review: z.boolean(),
  prepared_owner_approval: preparedOwnerPin.optional(),
  prepared_owner_unavailable: z.boolean().optional(),
  summary: z.object({ approved: z.int().nonnegative(), changes_requested: z.int().nonnegative() }),
});
export type PullDiscussionEvent = z.infer<typeof discussionEvent>;
export type PullDiscussionPage = z.infer<typeof discussionPage>;
export type PullDiscussionDraft = Pick<PullDiscussionEvent, 'kind' | 'body' | 'verdict'> & { head_revision?: string };

export async function fetchPullDiscussion(id: string, offset = 0, publicRepoId?: string): Promise<PullDiscussionPage> {
  return discussionPage.parse(await requestJson(
    `${publicRepoId ? `/api/v1/public/repositories/${encodeURIComponent(publicRepoId)}` : endpoint}/pulls/${encodeURIComponent(id)}/discussion?offset=${offset}`,
    { cache: 'no-store', errorLabel: 'Pull request discussion API' },
  ));
}

export async function postPullDiscussion(id: string, draft: PullDiscussionDraft): Promise<PullDiscussionEvent> {
  return discussionEvent.parse(await requestJson(`${endpoint}/pulls/${encodeURIComponent(id)}/discussion`, {
    method: 'POST', headers: mutationHeaders(), body: JSON.stringify(draft), errorLabel: 'Pull request discussion API',
  }));
}

export async function approvePreparedOwnerMerge(id: string, pins: PreparedOwnerPin): Promise<void> {
  await requestJson(`${endpoint}/pulls/${encodeURIComponent(id)}/prepared-code-owner-approval`, {
    method: 'POST', headers: mutationHeaders(), body: JSON.stringify(pins), errorLabel: 'Prepared merge approval',
  });
}

export async function setPullState(id: string, state: 'open' | 'closed'): Promise<void> {
  await requestJson(`${endpoint}/pulls/${encodeURIComponent(id)}/state`, {
    method: 'PATCH', headers: mutationHeaders(), body: JSON.stringify({ state }), errorLabel: 'Pull request API',
  });
}

export async function deleteWorkPull(id: string): Promise<void> {
  await requestJson(`${endpoint}/pulls/${encodeURIComponent(id)}`, {
    method: 'DELETE', headers: mutationHeaders(), errorLabel: 'Delete pull request',
  });
}
