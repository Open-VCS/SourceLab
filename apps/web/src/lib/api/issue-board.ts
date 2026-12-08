import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const lane = z.enum(['todo', 'in_progress', 'done']);
const board = z.object({
  revision: z.number().int().nonnegative(),
  enabled: z.boolean(),
  archived: z.boolean(),
  can_edit: z.boolean(),
  limit: z.number().int().positive(),
  cards: z.array(z.object({
    issue_id: z.uuid(),
    title: z.string(),
    state: z.enum(['open', 'closed']),
    lane,
    position: z.number().int().positive(),
  })),
});

export type IssueBoard = z.infer<typeof board>;
export type BoardLane = z.infer<typeof lane>;
export type BoardOperation = 'add' | 'move' | 'up' | 'down' | 'remove';
const path = (repo: string) => `/api/v1/repos/${encodeURIComponent(repo)}/issue-board`;

export async function getIssueBoard(repo: string): Promise<IssueBoard> {
  return board.parse(await requestJson(path(repo), { cache: 'no-store' }));
}

export async function changeIssueBoard(repo: string, update: {
  revision: number; operation: BoardOperation; issue_id: string; lane?: BoardLane;
}): Promise<IssueBoard> {
  return board.parse(await requestJson(path(repo), { method: 'PATCH', headers: mutationHeaders(), body: JSON.stringify(update) }));
}
