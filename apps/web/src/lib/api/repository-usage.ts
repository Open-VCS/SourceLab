import { z } from 'zod';

import { requestJson } from './request';

const count = z.int().nonnegative();

/** Server-side page size for the optional file-type breakdown. */
export const fileTypePageSize = 20;

const fileTypes = z.object({
  measurement_id: z.uuid(),
  page: z.int().positive(),
  pages: z.int().positive(),
  total: count,
  groups: z.array(z.object({
    extension: z.string(),
    bytes: count,
    files: z.int().positive(),
  })).max(fileTypePageSize),
}).refine(({ page, pages, total, groups }) =>
  pages === Math.max(1, Math.ceil(total / fileTypePageSize)) && page <= pages &&
  groups.length === Math.min(fileTypePageSize, total - (page - 1) * fileTypePageSize) &&
  new Set(groups.map(({ extension }) => extension)).size === groups.length,
);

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
    // Older servers and reports may carry only the location breakdown.
    file_types: fileTypes.optional(),
  })
  .refine(
    ({ bytes, files, groups }) =>
      groups.reduce((total, group) => total + group.bytes, 0) === bytes &&
      groups.reduce((total, group) => total + group.files, 0) === files,
    { message: 'Usage groups do not match the measured total.' },
  )
  .refine(({ bytes, files, file_types: types }) => {
    if (!types) return true;
    const groupedBytes = types.groups.reduce((sum, group) => sum + group.bytes, 0);
    const groupedFiles = types.groups.reduce((sum, group) => sum + group.files, 0);
    return types.total <= files && (types.pages === 1
      ? groupedBytes === bytes && groupedFiles === files
      : groupedBytes <= bytes && groupedFiles <= files);
  }, { message: 'File type groups do not match the measured totals.' });

export type RepositoryUsage = z.infer<typeof repositoryUsageSchema>;

export async function fetchRepositoryUsage(
  repositoryId: string,
  signal: AbortSignal,
  selection?: { measurement: string; page: number },
): Promise<RepositoryUsage> {
  const query = selection
    ? `?${new URLSearchParams({ measurement: selection.measurement, page: String(selection.page) })}`
    : '';
  const payload = await requestJson(
    `/api/v1/repos/${encodeURIComponent(repositoryId)}/usage${query}`,
    { cache: 'no-store', signal },
  );
  return repositoryUsageSchema.parse(payload);
}
