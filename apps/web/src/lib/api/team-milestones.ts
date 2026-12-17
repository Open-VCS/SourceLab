import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const milestone = z.object({
  id: z.uuid(),
  title: z.string(),
  revision: z.number().int().positive(),
  state: z.enum(['open', 'closed']),
  total: z.number().int().nonnegative(),
  closed: z.number().int().nonnegative(),
});
const item = z.object({
  issue_id: z.uuid(),
  work_number: z.number().int().positive().nullable(),
  title: z.string(),
  state: z.enum(['open', 'closed']),
  repository_owner: z.string(),
  repository_slug: z.string(),
  can_manage: z.boolean(),
});
const list = <T extends z.ZodType>(schema: T) =>
  z.object({
    items: z.array(schema),
    can_manage: z.boolean(),
    has_more: z.boolean(),
  });
export type TeamMilestone = z.infer<typeof milestone>;
export type MilestoneIssue = z.infer<typeof item>;
export type MilestonePage<T> = {
  items: T[];
  has_more: boolean;
  can_manage: boolean;
};
const collection = (team: string) =>
  `/api/v1/teams/${encodeURIComponent(team)}/milestones`;
const single = (team: string, id: string) =>
  `${collection(team)}/${encodeURIComponent(id)}`;
const read = (url: string) => requestJson(url, { cache: 'no-store' });
const savedMilestone = z.object({ id: z.uuid() });
const change = async (url: string, method: string, body?: object) =>
  savedMilestone.parse(
    await requestJson(url, {
      method,
      headers: mutationHeaders(),
      ...(body ? { body: JSON.stringify(body) } : {}),
    }),
  );
export const listTeamMilestones = async (team: string, page: number) =>
  list(milestone).parse(await read(`${collection(team)}?page=${page}`));
export const listMilestoneIssues = async (
  team: string,
  id: string,
  page: number,
  query?: string,
) => {
  const params = new URLSearchParams({ page: String(page) });
  if (query !== undefined) params.set('q', query);
  return list(item).parse(await read(`${single(team, id)}/issues?${params}`));
};
export const createTeamMilestone = (team: string, title: string) =>
  change(collection(team), 'POST', { title });
export const updateTeamMilestone = (
  team: string,
  m: TeamMilestone,
  title: string,
  state: TeamMilestone['state'],
) =>
  change(single(team, m.id), 'PATCH', { title, state, revision: m.revision });
export const linkMilestoneIssue = (
  team: string,
  id: string,
  issue: string,
  attach: boolean,
) =>
  change(
    `${single(team, id)}/issues/${encodeURIComponent(issue)}`,
    attach ? 'PUT' : 'DELETE',
  );
