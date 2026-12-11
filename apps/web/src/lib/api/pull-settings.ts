import { z } from 'zod';

import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const approvalMinimum = z.number().int().min(0).max(20);

const pullSettingsSchema = z.object({
  pulls_enabled: z.boolean(),
  invalidate_approvals_on_source_refresh: z.boolean().default(true),
  minimum_approvals: approvalMinimum,
  approval_policy: z.object({
    instance: approvalMinimum,
    organisation: approvalMinimum,
    effective: approvalMinimum,
  }).optional(),
  required_check_contexts: z.array(z.string()).max(20).default([]),
  merge_message_template: z.string(),
});

export type PullSettings = z.infer<typeof pullSettingsSchema>;

const path = (repositoryId: string): string =>
  `/api/v1/repos/${encodeURIComponent(repositoryId)}/pull-settings`;

export const fetchPullSettings = async (
  repositoryId: string,
): Promise<PullSettings> =>
  pullSettingsSchema.parse(await requestJson(path(repositoryId)));

export type PullSettingsChanges = Partial<Omit<PullSettings, 'approval_policy'>>;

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

const organisationGovernanceSchema = z.object({
  minimum_approvals: approvalMinimum,
  instance_minimum_approvals: approvalMinimum,
  effective_minimum_approvals: approvalMinimum,
});

export type OrganisationMergeGovernance = z.infer<typeof organisationGovernanceSchema>;

const organisationPath = (id: string): string =>
  `/api/v1/organisations/${encodeURIComponent(id)}/merge-governance`;

export const fetchOrganisationMergeGovernance = async (id: string): Promise<OrganisationMergeGovernance> =>
  organisationGovernanceSchema.parse(await requestJson(organisationPath(id)));

export const saveOrganisationMergeGovernance = async (id: string, minimum: number): Promise<OrganisationMergeGovernance> =>
  organisationGovernanceSchema.parse(await requestJson(organisationPath(id), {
    method: 'PUT',
    headers: mutationHeaders(),
    body: JSON.stringify({ minimum_approvals: minimum }),
  }));
