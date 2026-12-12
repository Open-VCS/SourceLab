import { z } from 'zod';
import { requestJson } from './request';

const date = z.string().regex(/^\d{4}-\d{2}-\d{2}$/);
const contributions = z.object({
  from: date,
  through: date,
  month: z.string().regex(/^\d{4}-\d{2}$/),
  days: z.array(z.object({ date, count: z.int().nonnegative() })).max(365),
  items: z.array(z.object({
    id: z.string(),
    kind: z.enum(['lore_revision', 'issue_opened', 'pull_request_opened', 'pull_request_reviewed']),
    title: z.string(),
    repository: z.string(),
    occurred_at: z.string(),
    href: z.string().regex(/^\/(?![/\\])/),
  })).max(50),
  has_more: z.boolean(),
});

export type ContributionPage = z.infer<typeof contributions>;

export async function fetchProfileContributions(inputs: {
  username: string;
  owner: boolean;
  month: string;
  signal: AbortSignal;
}): Promise<ContributionPage> {
  const { username, owner, month, signal } = inputs;
  const url = owner ? '/api/v1/user/profile/contributions' : `/api/v1/users/${encodeURIComponent(username)}/contributions`;
  return contributions.parse(await requestJson(month ? `${url}?${new URLSearchParams({ month })}` : url, {
    signal, cache: 'no-store', errorLabel: 'Profile activity',
  }));
}
