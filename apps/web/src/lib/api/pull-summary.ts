import { z } from 'zod';
import { repositoryEndpoint, withQuery } from './repository-endpoint';
import { requestJson } from './request';

const repositoryPull = z.object({
  id: z.string().min(1),
  title: z.string().min(1),
  state: z.string(),
  draft: z.boolean().optional(),
  source_branch: z.string(),
  target_branch: z.string(),
  updated_at: z.string(),
  href: z.string().startsWith('/dashboard/pulls/'),
});

export type RepositoryPull = z.infer<typeof repositoryPull>;

export const fetchRepositoryPulls = async (repoId: string, offset = 0) =>
  z.object({ items: z.array(repositoryPull), next_offset: z.int().nonnegative().nullable() }).parse(
    await requestJson(
      withQuery(repositoryEndpoint(repoId, 'pulls'), new URLSearchParams({ offset: offset.toString() })),
      { cache: 'no-store' },
    ),
  );
