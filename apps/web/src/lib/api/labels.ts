import { z } from 'zod';

import { mutationHeaders } from './csrf';
import { requestJson } from './request';

export const labelColorSchema = z
  .string()
  .regex(/^#[0-9a-fA-F]{6}$/, 'label colour must be a #RRGGBB value');

export const labelSchema = z.object({
  id: z.uuid(),
  repository_id: z.uuid(),
  name: z.string().min(1).max(64),
  color: labelColorSchema,
  description: z.string(),
  created_at: z.string(),
});

export const labelSummarySchema = z.object({
  id: z.uuid(),
  name: z.string().min(1),
  color: labelColorSchema,
});

export const milestoneStateSchema = z.enum(['open', 'closed']);

export const milestoneSchema = z.object({
  id: z.uuid(),
  repository_id: z.uuid(),
  title: z.string().min(1).max(255),
  description: z.string(),
  due_date: z.string().nullable(),
  state: milestoneStateSchema,
  created_at: z.string(),
  closed_at: z.string().nullable(),
  progress: z
    .object({
      closed: z.int().nonnegative(),
      total: z.int().nonnegative(),
    })
    .refine(({ closed, total }) => closed <= total)
    .optional(),
});

export const milestoneSummarySchema = z.object({
  id: z.uuid(),
  title: z.string().min(1),
  state: milestoneStateSchema,
});

export const assigneeSummarySchema = z.object({
  id: z.uuid(),
  username: z.string().min(1),
});

export const assigneeCandidateSchema = z.object({
  id: z.uuid(),
  username: z.string().min(1),
});

export const labelsResponseSchema = z.array(labelSchema);
export const milestonesResponseSchema = z.array(milestoneSchema);

export const issueLabelsResponseSchema = z.object({
  labels: z.array(labelSchema),
});

export const issueAssigneesResponseSchema = z.object({
  assignees: z.array(assigneeSummarySchema),
});

export const issueMilestoneResponseSchema = z.object({
  milestone: milestoneSchema.nullable(),
});

export const createLabelInputSchema = z.object({
  name: z.string().trim().min(1).max(64),
  color: labelColorSchema,
  description: z.string().max(255).default(''),
});

export const updateLabelInputSchema = createLabelInputSchema;

export const createMilestoneInputSchema = z.object({
  title: z.string().trim().min(1).max(255),
  description: z.string().max(4096).default(''),
  due_date: z.string().nullable().default(null),
  state: milestoneStateSchema.default('open'),
});

export const updateMilestoneInputSchema = z.object({
  title: z.string().trim().min(1).max(255),
  description: z.string().max(4096).default(''),
  due_date: z.string().nullable().default(null),
  state: milestoneStateSchema,
});

export const replaceIssueLabelsInputSchema = z.object({
  label_ids: z.array(z.uuid()).max(100),
});

export const replaceIssueAssigneesInputSchema = z.object({
  assignee_ids: z.array(z.uuid()).max(100),
});

export type Label = z.infer<typeof labelSchema>;
export type LabelSummary = z.infer<typeof labelSummarySchema>;
export type Milestone = z.infer<typeof milestoneSchema>;
export type MilestoneSummary = z.infer<typeof milestoneSummarySchema>;
export type MilestoneState = z.infer<typeof milestoneStateSchema>;
export type AssigneeSummary = z.infer<typeof assigneeSummarySchema>;
export type AssigneeCandidate = z.infer<typeof assigneeCandidateSchema>;
export type CreateLabelInput = z.input<typeof createLabelInputSchema>;
export type UpdateLabelInput = z.input<typeof updateLabelInputSchema>;
export type CreateMilestoneInput = z.input<typeof createMilestoneInputSchema>;
export type UpdateMilestoneInput = z.input<typeof updateMilestoneInputSchema>;

const repositoryLabelsPath = (repositoryId: string): string =>
  `/api/v1/repos/${encodeURIComponent(repositoryId)}/labels`;

const repositoryLabelPath = (repositoryId: string, labelId: string): string =>
  `${repositoryLabelsPath(repositoryId)}/${encodeURIComponent(labelId)}`;

const repositoryMilestonesPath = (repositoryId: string): string =>
  `/api/v1/repos/${encodeURIComponent(repositoryId)}/milestones`;

const repositoryMilestonePath = (
  repositoryId: string,
  milestoneId: string,
): string =>
  `${repositoryMilestonesPath(repositoryId)}/${encodeURIComponent(milestoneId)}`;

const issueLabelsPath = (repositoryId: string, issueId: string): string =>
  `/api/v1/repos/${encodeURIComponent(repositoryId)}/issues/${encodeURIComponent(issueId)}/labels`;

const issueAssigneesPath = (repositoryId: string, issueId: string): string =>
  `/api/v1/repos/${encodeURIComponent(repositoryId)}/issues/${encodeURIComponent(issueId)}/assignees`;

const issueMilestonePath = (repositoryId: string, issueId: string): string =>
  `/api/v1/repos/${encodeURIComponent(repositoryId)}/issues/${encodeURIComponent(issueId)}/milestone`;

export const listRepositoryLabels = async (
  repositoryId: string,
  signal?: AbortSignal,
): Promise<Label[]> => {
  const payload = await requestJson(repositoryLabelsPath(repositoryId), {
    signal,
    errorLabel: 'Label API',
  });
  return labelsResponseSchema.parse(payload);
};

export const createRepositoryLabel = async (
  repositoryId: string,
  input: CreateLabelInput,
): Promise<Label> => {
  const body = createLabelInputSchema.parse(input);
  const payload = await requestJson(repositoryLabelsPath(repositoryId), {
    method: 'POST',
    body: JSON.stringify(body),
    headers: mutationHeaders(),
    errorLabel: 'Label API',
  });
  return labelSchema.parse(payload);
};

export const updateRepositoryLabel = async (
  repositoryId: string,
  labelId: string,
  input: UpdateLabelInput,
): Promise<Label> => {
  const body = updateLabelInputSchema.parse(input);
  const payload = await requestJson(
    repositoryLabelPath(repositoryId, labelId),
    {
      method: 'PATCH',
      body: JSON.stringify(body),
      headers: mutationHeaders(),
      errorLabel: 'Label API',
    },
  );
  return labelSchema.parse(payload);
};

export const deleteRepositoryLabel = async (
  repositoryId: string,
  labelId: string,
): Promise<void> => {
  await requestJson(repositoryLabelPath(repositoryId, labelId), {
    method: 'DELETE',
    headers: mutationHeaders(),
    errorLabel: 'Label API',
  });
};

export const listRepositoryMilestones = async (
  repositoryId: string,
): Promise<Milestone[]> => {
  const payload = await requestJson(repositoryMilestonesPath(repositoryId), {
    errorLabel: 'Milestone API',
  });
  return milestonesResponseSchema.parse(payload);
};

export const createRepositoryMilestone = async (
  repositoryId: string,
  input: CreateMilestoneInput,
): Promise<Milestone> => {
  const body = createMilestoneInputSchema.parse(input);
  const payload = await requestJson(repositoryMilestonesPath(repositoryId), {
    method: 'POST',
    body: JSON.stringify(body),
    headers: mutationHeaders(),
    errorLabel: 'Milestone API',
  });
  return milestoneSchema.parse(payload);
};

export const updateRepositoryMilestone = async (
  repositoryId: string,
  milestoneId: string,
  input: UpdateMilestoneInput,
): Promise<Milestone> => {
  const body = updateMilestoneInputSchema.parse(input);
  const payload = await requestJson(
    repositoryMilestonePath(repositoryId, milestoneId),
    {
      method: 'PATCH',
      body: JSON.stringify(body),
      headers: mutationHeaders(),
      errorLabel: 'Milestone API',
    },
  );
  return milestoneSchema.parse(payload);
};

export const deleteRepositoryMilestone = async (
  repositoryId: string,
  milestoneId: string,
): Promise<void> => {
  await requestJson(repositoryMilestonePath(repositoryId, milestoneId), {
    method: 'DELETE',
    headers: mutationHeaders(),
    errorLabel: 'Milestone API',
  });
};

export const listIssueLabels = async (
  repositoryId: string,
  issueId: string,
): Promise<Label[]> => {
  const payload = await requestJson(issueLabelsPath(repositoryId, issueId), {
    errorLabel: 'Label API',
  });
  return issueLabelsResponseSchema.parse(payload).labels;
};

export const replaceIssueLabels = async (
  repositoryId: string,
  issueId: string,
  labelIds: string[],
): Promise<Label[]> => {
  const body = replaceIssueLabelsInputSchema.parse({ label_ids: labelIds });
  const payload = await requestJson(issueLabelsPath(repositoryId, issueId), {
    method: 'PUT',
    body: JSON.stringify(body),
    headers: mutationHeaders(),
    errorLabel: 'Label API',
  });
  return issueLabelsResponseSchema.parse(payload).labels;
};

export const listIssueAssignees = async (
  repositoryId: string,
  issueId: string,
): Promise<AssigneeSummary[]> => {
  const payload = await requestJson(issueAssigneesPath(repositoryId, issueId), {
    errorLabel: 'Assignee API',
  });
  return issueAssigneesResponseSchema.parse(payload).assignees;
};

export const replaceIssueAssignees = async (
  repositoryId: string,
  issueId: string,
  assigneeIds: string[],
): Promise<AssigneeSummary[]> => {
  const body = replaceIssueAssigneesInputSchema.parse({
    assignee_ids: assigneeIds,
  });
  const payload = await requestJson(issueAssigneesPath(repositoryId, issueId), {
    method: 'PUT',
    body: JSON.stringify(body),
    headers: mutationHeaders(),
    errorLabel: 'Assignee API',
  });
  return issueAssigneesResponseSchema.parse(payload).assignees;
};

export const setIssueMilestone = async (
  repositoryId: string,
  issueId: string,
  milestoneId: string | null,
): Promise<Milestone | null> => {
  const payload = await requestJson(issueMilestonePath(repositoryId, issueId), {
    method: 'PATCH',
    body: JSON.stringify({ milestone_id: milestoneId }),
    headers: mutationHeaders(),
    errorLabel: 'Milestone API',
  });
  return issueMilestoneResponseSchema.parse(payload).milestone;
};

// Assignment accepts any registered user, matching the backend rule that an
// assignee must exist but need not be a repository collaborator.
export const searchAssigneeCandidates = async (
  query: string,
): Promise<AssigneeCandidate[]> => {
  const trimmed = query.trim();
  if (trimmed.length === 0) return [];
  const payload = await requestJson(
    `/api/v1/users/search?query=${encodeURIComponent(trimmed)}`,
    { errorLabel: 'User API' },
  );
  return z.array(assigneeCandidateSchema).parse(payload);
};
