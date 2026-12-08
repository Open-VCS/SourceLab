import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

export const reportCategories = [
  { id: 'spam', label: 'Spam or misleading content' },
  { id: 'abuse', label: 'Harassment or abuse' },
  { id: 'malware', label: 'Malicious content' },
  { id: 'other', label: 'Other concern' },
] as const;

export type ReportCategory = (typeof reportCategories)[number]['id'];
export type ReportStatus = 'open' | 'resolved' | 'dismissed';
const reportSchema = z.object({
  id: z.uuid(),
  repository_id: z.uuid(),
  repository_path: z.string().min(1),
  category: z.enum(['spam', 'abuse', 'malware', 'other']),
  reason: z.string(),
  status: z.enum(['open', 'resolved', 'dismissed']),
  created_at: z.string(),
  resolved_at: z.string().nullable(),
});
const pageSchema = z.object({
  items: z.array(reportSchema),
  next_after: z.uuid().nullable(),
});
export type RepositoryReport = z.infer<typeof reportSchema>;

export async function submitRepositoryReport(id: string, category: ReportCategory, reason: string): Promise<void> {
  await requestJson(`/api/v1/repos/${encodeURIComponent(id)}/report`, {
    method: 'POST',
    headers: mutationHeaders(),
    body: JSON.stringify({ category, reason }),
  });
}

const moderationEndpoint = '/api/v1/admin/repository-reports';

export async function listRepositoryReports(status: ReportStatus, after: string | null = null) {
  const query = new URLSearchParams({ status });
  if (after) query.set('after', after);
  return pageSchema.parse(await requestJson(`${moderationEndpoint}?${query}`, { cache: 'no-store' }));
}

export async function resolveRepositoryReport(id: string, status: Exclude<ReportStatus, 'open'>): Promise<void> {
  await requestJson(`${moderationEndpoint}/${encodeURIComponent(id)}`, {
    method: 'PATCH',
    headers: mutationHeaders(),
    body: JSON.stringify({ status }),
  });
}
