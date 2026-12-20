import { addCodeBranch } from '../repositories/public-code';
import { z } from 'zod';

import { requestJson } from './request';

const hash = z.string().regex(/^[0-9a-f]{64}$/);
const repositoryLanguagesSchema = z.object({
  revision: hash,
  bytes: z.int().nonnegative(),
  groups: z.array(
    z.object({ name: z.string().min(1), bytes: z.int().positive() }),
  ).max(7),
}).refine(({ bytes, groups }) =>
  groups.reduce((total, group) => total + group.bytes, 0) === bytes,
);

export type RepositoryLanguages = z.infer<typeof repositoryLanguagesSchema>;

export async function fetchRepositoryLanguages(
  repositoryId: string,
  revision: string,
  signal: AbortSignal,
  codeBranch?: string,
): Promise<RepositoryLanguages> {
  const query = new URLSearchParams({ revision });
  addCodeBranch(query, codeBranch);
  const payload = await requestJson(
    `/api/v1/repos/${encodeURIComponent(repositoryId)}/languages?${query}`,
    { cache: 'no-store', signal },
  );
  const result = repositoryLanguagesSchema.parse(payload);
  if (result.revision !== revision) throw new Error('Language breakdown revision did not match.');
  return result;
}
