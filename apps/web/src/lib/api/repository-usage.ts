import { z } from 'zod';

import { requestJson } from './request';

const count = z.int().nonnegative();

export const repositoryUsageSchema = z
  .object({
    branch: z.string().min(1),
    revision: z.string().regex(/^[0-9a-f]{64}$/i),
    measured_at: z.iso.datetime(),
    bytes: count,
    files: count,
    excluded_entries: count,
    groups: z
      .array(
        z.object({
          kind: z.enum(['directory', 'root', 'other']),
          name: z.string(),
          bytes: count,
          files: count,
        }),
      )
      .max(6),
  })
  .refine(
    ({ bytes, files, groups }) =>
      groups.reduce((total, group) => total + group.bytes, 0) === bytes &&
      groups.reduce((total, group) => total + group.files, 0) === files,
    { message: 'Usage groups do not match the measured total.' },
  );

export type RepositoryUsage = z.infer<typeof repositoryUsageSchema>;

export async function fetchRepositoryUsage(
  repositoryId: string,
  signal: AbortSignal,
): Promise<RepositoryUsage> {
  const payload = await requestJson(
    `/api/v1/repos/${encodeURIComponent(repositoryId)}/usage`,
    { cache: 'no-store', signal },
  );
  return repositoryUsageSchema.parse(payload);
}
