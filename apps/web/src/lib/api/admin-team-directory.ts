import { z } from 'zod';
import { readJsonWithDeadline } from './read-deadline';
import { requestErrorWithStatus } from './request';

const count = z.int().nonnegative();
const teamSchema = z.object({
  id: z.string().min(1),
  name: z.string(),
  slug: z.string().min(1),
  active_member_count: count,
  active_owner_count: count,
  repository_count: count,
});
const directorySchema = z.object({
  items: z.array(teamSchema).max(25),
  next_after: z.string().min(1).nullable(),
});

export type DirectoryTeam = z.infer<typeof teamSchema>;

export async function listAdminTeams(q: string, after: string | null, lifecycle: AbortSignal) {
  const query = new URLSearchParams();
  if (q) query.set('q', q);
  if (after) query.set('after', after);
  return directorySchema.parse(await readJsonWithDeadline(`/api/v1/admin/teams?${query}`, {
    signal: lifecycle,
    errorLabel: 'Team directory API',
    createError: requestErrorWithStatus,
  }, 'SourceLab did not respond to the Team directory request.'));
}
