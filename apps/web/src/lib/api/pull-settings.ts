import { z } from 'zod';

import { mutationHeaders } from './csrf';
import { requestJson } from './request';

export const maxPullCommits = 1000;
const commitLimit = z.number().int().min(0).max(maxPullCommits);
export const validPullCommitLimit = (value: number | undefined): boolean => commitLimit.safeParse(value).success;

const approvalMinimum = z.number().int().min(0).max(20);

const mergeRequirement = z.object({ instance: z.boolean(), team: z.boolean(), effective: z.boolean() });

const pullSettingsSchema = z.object({
  pull_max_commits: commitLimit.default(0),
  pull_commit_policy: z.object({ instance: commitLimit, team: commitLimit, repository: commitLimit, effective: commitLimit }).optional(),
  pulls_enabled: z.boolean(),
  invalidate_approvals_on_source_refresh: z.boolean().default(true),
  require_merge_head_revision: z.boolean().default(false),
  merge_head_revision_policy: mergeRequirement.optional(),
  require_resolved_merge_threads: z.boolean().default(false),
  retain_merge_source_branch: z.boolean().default(false),
  merge_source_branch_policy: mergeRequirement.optional(),
  merge_discussion_policy: mergeRequirement.optional(),
  refreshed_source_approval_policy: mergeRequirement.optional(),
  require_code_owner_approval: z.boolean().optional(),
  code_owner_approval_policy: mergeRequirement.optional(),
  minimum_approvals: approvalMinimum,
  approval_policy: z.object({
    instance: approvalMinimum,
    team: approvalMinimum,
    effective: approvalMinimum,
  }).optional(),
  required_check_contexts: z.array(z.string()).max(20).default([]),
  required_check_policy: z.object({
    instance: z.array(z.string()).max(20),
    team: z.array(z.string()).max(20),
    effective: z.array(z.string()).max(60),
  }).optional(),
  merge_message_template: z.string(),
});

export type PullSettings = z.infer<typeof pullSettingsSchema>;

const path = (repositoryId: string): string =>
  `/api/v1/repos/${encodeURIComponent(repositoryId)}/pull-settings`;

export const fetchPullSettings = async (
  repositoryId: string,
): Promise<PullSettings> =>
  pullSettingsSchema.parse(await requestJson(path(repositoryId)));

export type PullSettingsChanges = Partial<Omit<PullSettings, 'approval_policy' | 'merge_head_revision_policy' | 'merge_discussion_policy' | 'merge_source_branch_policy' | 'refreshed_source_approval_policy' | 'required_check_policy' | 'code_owner_approval_policy' | 'pull_commit_policy'>>;

export const savePullSettings = async (
  repositoryId: string,
  updates: PullSettingsChanges,
): Promise<PullSettings> =>
  pullSettingsSchema.parse(
    await requestJson(path(repositoryId), {
      method: 'PATCH',
      headers: mutationHeaders(),
      body: JSON.stringify(updates),
    }),
  );

const teamGovernanceSchema = z.object({
  pull_max_commits: commitLimit.default(0),
  instance_pull_max_commits: commitLimit.optional(),
  effective_pull_max_commits: commitLimit.optional(),
  minimum_approvals: approvalMinimum,
  instance_minimum_approvals: approvalMinimum,
  effective_minimum_approvals: approvalMinimum,
  required_check_contexts: z.array(z.string()).max(20).default([]),
  instance_required_check_contexts: z.array(z.string()).max(20).default([]),
  effective_required_check_contexts: z.array(z.string()).max(40).default([]),
  require_code_owner_approval: z.boolean().optional(),
  instance_requires_code_owner_approval: z.boolean().optional(),
  effective_requires_code_owner_approval: z.boolean().optional(),
  require_merge_head_revision: z.boolean().default(false),
  require_refreshed_source_approval: z.boolean().optional(),
  instance_requires_refreshed_source_approval: z.boolean().optional(),
  effective_requires_refreshed_source_approval: z.boolean().optional(),
  require_resolved_merge_threads: z.boolean().default(false),
  retain_merge_source_branch: z.boolean().default(false),
  instance_retains_merge_source_branch: z.boolean().optional(),
  effective_retains_merge_source_branch: z.boolean().optional(),
  instance_requires_resolved_merge_threads: z.boolean().default(false),
  effective_requires_resolved_merge_threads: z.boolean().default(false),
  instance_requires_merge_head_revision: z.boolean().default(false),
  effective_requires_merge_head_revision: z.boolean().default(false),
});

export type TeamMergeGovernance = z.infer<typeof teamGovernanceSchema>;

const teamPath = (id: string): string =>
  `/api/v1/teams/${encodeURIComponent(id)}/merge-governance`;

export const fetchTeamMergeGovernance = async (id: string): Promise<TeamMergeGovernance> =>
  teamGovernanceSchema.parse(await requestJson(teamPath(id)));

export const saveTeamMergeGovernance = async (id: string, changes: Partial<Pick<TeamMergeGovernance, 'minimum_approvals' | 'require_merge_head_revision' | 'require_resolved_merge_threads' | 'retain_merge_source_branch' | 'require_refreshed_source_approval' | 'required_check_contexts' | 'require_code_owner_approval' | 'pull_max_commits'>>): Promise<TeamMergeGovernance> =>
  teamGovernanceSchema.parse(await requestJson(teamPath(id), {
    method: 'PUT',
    headers: mutationHeaders(),
    body: JSON.stringify(changes),
  }));
