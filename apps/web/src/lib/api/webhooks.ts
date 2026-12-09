import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const endpoint = z.object({ id: z.string(), url: z.string(), dropped: z.number(), events: z.array(z.string()).default(["release.published"]) });
const delivery = z.object({
  id: z.string(), event: z.string(), state: z.enum(['queued', 'sending', 'delivered', 'failed']),
  attempts: z.number(), status_code: z.number(), error: z.string(),
  next_attempt_unix: z.number(), created_unix: z.number(), can_retry: z.boolean().default(false),
});

export type Webhook = z.infer<typeof endpoint>;
export type WebhookDelivery = z.infer<typeof delivery>;
const route = (repo: string, hook = '') =>
  `/api/v1/repos/${encodeURIComponent(repo)}/webhooks${hook ? `/${encodeURIComponent(hook)}` : ''}`;

export async function listWebhooks(repo: string) {
  return z.object({ items: z.array(endpoint), events: z.array(z.string()) }).parse(await requestJson(route(repo), { cache: 'no-store' }));
}

export async function addWebhook(repo: string, url: string, secret: string, events: string[]) {
  return endpoint.parse(await requestJson(route(repo), {
    method: 'POST', headers: mutationHeaders(), body: JSON.stringify({ url, secret, events }),
  }));
}

export async function listWebhookDeliveries(repo: string, hook: string) {
  return z.object({ items: z.array(delivery) }).parse(await requestJson(`${route(repo, hook)}/deliveries`, { cache: 'no-store' }));
}

export async function pingWebhook(repo: string, hook: string) {
  await requestJson(`${route(repo, hook)}/ping`, { method: 'POST', headers: mutationHeaders() });
}

export async function removeWebhook(repo: string, hook: string) {
  await requestJson(route(repo, hook), { method: 'DELETE', headers: mutationHeaders() });
}

export async function updateWebhookEvents(repo: string, hook: string, events: string[]) {
  return endpoint.parse(await requestJson(route(repo, hook), {
    method: 'PATCH', headers: mutationHeaders(), body: JSON.stringify({ events }),
  }));
}

export async function retryWebhookDelivery(repo: string, hook: string, deliveryId: string) {
  await requestJson(`${route(repo, hook)}/deliveries/${encodeURIComponent(deliveryId)}/retry`, {
    method: 'POST', headers: mutationHeaders(),
  });
}
