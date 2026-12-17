import { z } from 'zod';
import { listPageSchema } from './list-page';
import { repositoryEndpoint, withQuery } from './repository-endpoint';
import { requestJson } from './request';
import { workNumberSchema } from './work-number';

const repositoryPull = z.object({
  id: z.string().min(1),
  number: workNumberSchema,
  title: z.string().min(1),
  state: z.string(),
  draft: z.boolean().optional(),
  source_branch: z.string(),
  target_branch: z.string(),
  updated_at: z.string(),
  href: z.string().startsWith('/dashboard/pulls/'),
});

export type RepositoryPull = z.infer<typeof repositoryPull>;

export type RepositoryPullState = 'open' | 'merged' | 'closed';

const repositoryPullPage = listPageSchema(repositoryPull);

export const fetchRepositoryPulls = async (
  repoId: string,
  options: { page: number; state?: RepositoryPullState; q?: string },
  signal?: AbortSignal,
) => {
  const query = new URLSearchParams({ page: String(options.page) });
  if (options.state) query.set('state', options.state);
  if (options.q) query.set('q', options.q);
  return repositoryPullPage.parse(await requestJson(
    withQuery(repositoryEndpoint(repoId, 'pulls'), query), { cache: 'no-store', signal },
  ));
};
