import { z } from 'zod';
import { readJsonWithDeadline } from './read-deadline';
import { requestErrorWithStatus } from './request';

const count = z.int().nonnegative();
const contributorSchema = z.object({
  kind: z.enum(['verified', 'recorded', 'unknown']),
  label: z.string().min(1),
  count: count.positive(),
});
const commitActivitySchema = z.object({
  state: z.enum(['collecting', 'observed', 'incomplete', 'unavailable']),
  checked_at: z.iso.datetime().nullable(),
  branch_count: count.nullable(),
  contributors: z.array(contributorSchema),
});

const reportSchema = z.object({
  observed_at: z.iso.datetime(),
  // During an upgrade the previous server may not provide commit activity.
  // The old web-only count is not a substitute for either null field.
  commit_activity: commitActivitySchema.optional(),
  days: z.array(z.object({
    date: z.iso.date(),
    commits: count.nullable().optional(),
    web_commits: count,
    issues_opened: count.nullable(),
    pulls_opened: count.nullable(),
  })).length(30),
});

export type RepositoryActivity = z.infer<typeof reportSchema>;
export type RepositoryCommitContributor = z.infer<typeof contributorSchema>;

export async function fetchRepositoryActivity(repositoryId: string, signal: AbortSignal): Promise<RepositoryActivity> {
  return reportSchema.parse(await readJsonWithDeadline(
    `/api/v1/repos/${encodeURIComponent(repositoryId)}/activity`,
    { signal, createError: requestErrorWithStatus, errorLabel: 'Repository activity API' },
    'SourceLab did not respond to the repository activity request.',
  ));
}
