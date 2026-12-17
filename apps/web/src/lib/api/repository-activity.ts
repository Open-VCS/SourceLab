import { z } from 'zod';
import { readJsonWithDeadline } from './read-deadline';
import { requestErrorWithStatus } from './request';

const count = z.int().nonnegative();
const reportSchema = z.object({
  observed_at: z.iso.datetime(),
  days: z.array(z.object({
    date: z.iso.date(),
    web_commits: count,
    issues_opened: count.nullable(),
    pulls_opened: count.nullable(),
  })).length(30),
});

export type RepositoryActivity = z.infer<typeof reportSchema>;

export async function fetchRepositoryActivity(repositoryId: string, signal: AbortSignal): Promise<RepositoryActivity> {
  return reportSchema.parse(await readJsonWithDeadline(
    `/api/v1/repos/${encodeURIComponent(repositoryId)}/activity`,
    { signal, createError: requestErrorWithStatus, errorLabel: 'Repository activity API' },
    'SourceLab did not respond to the repository activity request.',
  ));
}
