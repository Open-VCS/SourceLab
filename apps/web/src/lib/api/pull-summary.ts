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
  // Older servers returned the dashboard link. Newer ones return a canonical
  // repository link; never accept an absolute URL or a navigation segment.
  href: z.string().refine((href) => {
    const parts = href.split('/');
    const [, owner, repo, pulls] = parts;
    const canonical = parts.length === 5 && pulls === 'pulls';
    const legacy = parts.length === 4 && owner === 'dashboard' && repo === 'pulls';
    if (parts[0] !== '' || !(canonical || legacy)) return false;
    try {
      return parts.slice(1).every((part) => {
        const decoded = decodeURIComponent(part);
        return decoded !== '' && decoded !== '.' && decoded !== '..' && !/[\\/?#\s]/u.test(decoded);
      });
    } catch { return false; }
  }),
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
