import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const watchStatus = z.object({ watching: z.boolean(), count: z.int().nonnegative() });

const notificationSchema = z.object({
  id: z.string(),
  kind: z.enum([
    'issue_opened', 'issue_commented', 'pull_request_opened',
    'pull_request_merged', 'pull_request_commented', 'pull_request_reviewed',
  ]),
  title: z.string(),
  repository: z.string(),
  actor: z.string(),
  occurred_at: z.iso.datetime(),
  href: z.string().refine((href) => href.startsWith('/') &&
    !href.startsWith('//') && !href.includes('\\')),
  read: z.boolean(),
});
const notificationPage = z.object({
  items: z.array(notificationSchema),
  next_offset: z.int().nonnegative().nullable(),
});

export type WatchStatus = z.infer<typeof watchStatus>;
export type RepositoryNotification = z.infer<typeof notificationSchema>;

const path = (repoId: string) => `/api/v1/repos/${encodeURIComponent(repoId)}/watch`;
const inbox = '/api/v1/user/work/notifications';

export async function readRepositoryWatch(repoId: string, signal: AbortSignal): Promise<WatchStatus> {
  return watchStatus.parse(await requestJson(path(repoId), { signal, cache: 'no-store' }));
}

export async function setRepositoryWatch(repoId: string, watch: boolean): Promise<WatchStatus> {
  return watchStatus.parse(await requestJson(path(repoId), {
    method: watch ? 'PUT' : 'DELETE', headers: mutationHeaders(),
  }));
}

export async function readRepositoryNotifications(offset: number, signal: AbortSignal) {
  return notificationPage.parse(await requestJson(
    `${inbox}?${new URLSearchParams({ offset: String(offset) })}`, { signal, cache: 'no-store' },
  ));
}

export async function markRepositoryNotificationRead(item: RepositoryNotification): Promise<void> {
  const eventId = item.id.slice(item.kind.length + 1);
  await requestJson(`${inbox}/${item.kind}/${encodeURIComponent(eventId)}/read`, {
    method: 'PUT', headers: mutationHeaders(),
  });
}
