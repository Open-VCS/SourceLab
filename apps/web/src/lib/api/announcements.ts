import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { readWithDeadline } from './read-deadline';
import { requestJson } from './request';

export const announcementAudience = z.enum(['public', 'signed_in']);
export const announcementSeverity = z.enum(['info', 'warning', 'critical']);
export const announcementSeverities = { info: 'Information', warning: 'Warning', critical: 'Critical' } as const;

const fields = z.object({
  title: z.string(),
  message: z.string(),
  audience: announcementAudience,
  severity: announcementSeverity,
  dismissible: z.boolean(),
  starts_at: z.iso.datetime().nullable(),
  ends_at: z.iso.datetime().nullable(),
});

const announcementSchema = fields.extend({
  id: z.uuid(),
  revision: z.uuid(),
  starts_at: z.iso.datetime(),
});
export type Announcement = z.infer<typeof announcementSchema>;
export type AnnouncementDraft = z.infer<typeof fields>;

const adminPath = '/api/v1/admin/announcements';
const readPage = z.object({ items: z.array(announcementSchema).max(25), next_offset: z.int().nonnegative().nullable() });
export const announcementsChanged = 'versionlab:announcements-changed';

export function fetchActiveAnnouncements(abort: AbortSignal): Promise<Announcement[]> {
  return readWithDeadline(async (deadline) => z.array(announcementSchema).max(5).parse(
    await requestJson('/api/v1/instance/announcements', { signal: AbortSignal.any([abort, deadline]), cache: 'no-store' }),
  ), 'VersionLab did not respond to the announcement request.');
}

export function fetchAdminAnnouncements(offset: number, abort: AbortSignal) {
  return readWithDeadline(async (deadline) => readPage.parse(
    await requestJson(`${adminPath}?offset=${offset}`, { signal: AbortSignal.any([abort, deadline]), cache: 'no-store' }),
  ), 'VersionLab did not respond to the announcement request.');
}

export async function saveAnnouncement(draft: AnnouncementDraft, source?: Announcement): Promise<Announcement> {
  const path = source ? `${adminPath}/${encodeURIComponent(source.id)}` : adminPath;
  return announcementSchema.parse(await requestJson(path, {
    method: source ? 'PUT' : 'POST',
    headers: mutationHeaders(),
    body: JSON.stringify({ ...draft, ...(source ? { revision: source.revision } : {}) }),
  }));
}

export async function removeAnnouncement(source: Announcement): Promise<void> {
  const headers = { ...mutationHeaders(), 'If-Match': `"${source.revision}"` };
  await requestJson(`${adminPath}/${encodeURIComponent(source.id)}`, { method: 'DELETE', headers });
}
