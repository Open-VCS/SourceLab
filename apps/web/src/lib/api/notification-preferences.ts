import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const categories = z.object({ issues: z.boolean(), pull_requests: z.boolean(), reviews: z.boolean() });
const envelope = z.object({ enabled: categories });
const change = z.object({ enabled: z.boolean() });
const path = '/api/v1/user/work/notification-preferences';

export type NotificationPreferences = z.infer<typeof categories>;
export type NotificationCategory = keyof NotificationPreferences;

export async function readNotificationPreferences(signal: AbortSignal): Promise<NotificationPreferences> {
  return envelope.parse(await requestJson(path, { signal, cache: 'no-store' })).enabled;
}

export async function saveNotificationPreference(category: NotificationCategory, enabled: boolean): Promise<boolean> {
  return change.parse(await requestJson(`${path}/${category}`, {
    method: 'PUT', headers: mutationHeaders(), body: JSON.stringify({ enabled }),
  })).enabled;
}
