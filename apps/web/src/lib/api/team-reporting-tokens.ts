import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestErrorWithStatus, requestJson } from './request';

const knownScope = z.enum(['team:repositories:read', 'team:issues:read']);
export type ReportingScope = z.infer<typeof knownScope>;

const repository = z.object({ id: z.uuid(), slug: z.string(), project: z.string(), visibility: z.enum(['public', 'private']) });
export type ReportingRepository = z.infer<typeof repository>;

const tokenSummary = z.object({
  id: z.uuid(), name: z.string(), scopes: z.array(knownScope), repositories: z.array(repository),
  issuer_id: z.uuid(), created_at: z.number(), expires_at: z.number(), revoked_at: z.number(),
});
export type ReportingToken = z.infer<typeof tokenSummary>;

const choicePage = z.object({ items: z.array(repository), next_after: z.union([z.uuid(), z.literal('')]) });
const issuedToken = tokenSummary.extend({ token: z.string().startsWith('sl_team_report_') });
const endpoint = (team: string) => `/api/v1/teams/${encodeURIComponent(team)}/access-tokens`;
const protectedRead = { cache: 'no-store', createError: requestErrorWithStatus } as const;

export async function fetchReportingTokens(team: string, signal?: AbortSignal) {
  return z.array(tokenSummary).parse(await requestJson(endpoint(team), { ...protectedRead, signal }));
}

export async function findReportingRepositories(team: string, q: string, after: string, signal?: AbortSignal) {
  const filters = new URLSearchParams({ q });
  if (after) filters.set('after', after);
  return choicePage.parse(await requestJson(`${endpoint(team)}/repositories?${filters}`, { ...protectedRead, signal }));
}

export async function issueReportingToken(team: string, input: {
  name: string; scopes: ReportingScope[]; repository_ids: string[]; expires_in_days: number; replace_token_id?: string;
}) {
  return issuedToken.parse(await requestJson(endpoint(team), {
    ...protectedRead, method: 'POST', headers: mutationHeaders(), body: JSON.stringify(input),
  }));
}

export async function revokeReportingToken(team: string, token: string, repo?: string) {
  const base = `${endpoint(team)}/${encodeURIComponent(token)}`;
  const path = repo ? `${base}/repositories/${encodeURIComponent(repo)}` : base;
  await requestJson(path, { ...protectedRead, method: 'DELETE', headers: mutationHeaders() });
}
