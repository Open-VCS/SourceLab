import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestErrorWithStatus, requestJson } from './request';

const lane = z.enum(['todo', 'in_progress', 'done']);
const card = z.object({
  issue_id: z.uuid(),
  title: z.string(),
  state: z.enum(['open', 'closed']),
  lane,
  position: z.number().int().positive(),
});
const teamBoard = z.object({
  cards: z.array(card.extend({ repository_owner: z.string(), repository_slug: z.string() })),
  has_more: z.boolean(),
});
export const boardLanes = [
  { id: 'todo', title: 'To do' }, { id: 'in_progress', title: 'In progress' }, { id: 'done', title: 'Done' },
] as const;
const board = z.object({
  revision: z.number().int().nonnegative(),
  enabled: z.boolean(),
  archived: z.boolean(),
  can_edit: z.boolean(),
  limit: z.number().int().positive(),
  cards: z.array(card),
});

export type IssueBoard = z.infer<typeof board>;
export type BoardLane = z.infer<typeof lane>;
export type BoardOperation = 'add' | 'move' | 'up' | 'down' | 'remove';
const path = (repo: string) => `/api/v1/repos/${encodeURIComponent(repo)}/issue-board`;

export async function getIssueBoard(repo: string): Promise<IssueBoard> {
  return board.parse(await requestJson(path(repo), { cache: 'no-store', createError: requestErrorWithStatus }));
}

export async function changeIssueBoard(repo: string, update: {
  revision: number; operation: BoardOperation; issue_id: string; lane?: BoardLane;
}): Promise<IssueBoard> {
  return board.parse(await requestJson(path(repo), {
    method: 'PATCH', headers: mutationHeaders(), body: JSON.stringify(update), createError: requestErrorWithStatus,
  }));
}

export type TeamIssueBoardPage = z.infer<typeof teamBoard>;
export async function getTeamIssueBoard(team: string, page: number): Promise<TeamIssueBoardPage> {
  return teamBoard.parse(await requestJson(`/api/v1/teams/${encodeURIComponent(team)}/issue-board?page=${page}`, { cache: 'no-store' }));
}

const teamProjectBoardPath = (team: string) => `/api/v1/teams/${encodeURIComponent(team)}/project-board`;
const teamProjectBoardCard = card.extend({ repository_owner: z.string(), repository_slug: z.string() });
const teamProjectBoard = z.object({
  revision: z.number().int().nonnegative(),
  can_edit: z.boolean(),
  limit: z.number().int().positive(),
  unavailable: z.number().int().nonnegative(),
  cards: z.array(teamProjectBoardCard),
});
const teamProjectIssue = teamProjectBoardCard.pick({ issue_id: true, title: true, repository_owner: true, repository_slug: true });
export type TeamProjectBoard = z.infer<typeof teamProjectBoard>;
export type TeamProjectIssue = z.infer<typeof teamProjectIssue>;
export async function getTeamProjectBoard(team: string): Promise<TeamProjectBoard> {
  return teamProjectBoard.parse(await requestJson(teamProjectBoardPath(team), { cache: 'no-store' }));
}
export async function searchTeamProjectIssues(team: string, query: string): Promise<TeamProjectIssue[]> {
  const params = new URLSearchParams({ q: query });
  return z.array(teamProjectIssue).parse(await requestJson(`${teamProjectBoardPath(team)}/issues?${params}`, { cache: 'no-store' }));
}
export async function editTeamProjectBoard(team: string, update: {
  revision: number; operation: 'add' | 'move' | 'remove' | 'remove_unavailable'; issue_id?: string; lane?: BoardLane;
}): Promise<TeamProjectBoard> {
  return teamProjectBoard.parse(await requestJson(teamProjectBoardPath(team), {
    method: 'PATCH', headers: mutationHeaders(), body: JSON.stringify(update),
  }));
}
