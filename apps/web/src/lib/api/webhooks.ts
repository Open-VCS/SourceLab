import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const pauseReason = z.enum(['', 'instance_policy', 'instance_read_only']).default('');
export type WebhookPauseReason = z.infer<typeof pauseReason>;
const endpoint = z.object({ id: z.string(), url: z.string(), dropped: z.number(), events: z.array(z.string()).default(["release.published"]), paused: z.boolean().default(false) });
const delivery = z.object({
  id: z.string(), event: z.string(), state: z.enum(['queued', 'sending', 'delivered', 'failed']),
  attempts: z.number(), status_code: z.number(), error: z.string(),
  next_attempt_unix: z.number(), created_unix: z.number(), can_retry: z.boolean().default(false),
});

export type Webhook = z.infer<typeof endpoint>;
export type WebhookDelivery = z.infer<typeof delivery>;
export type WebhookScope =
  | { kind: 'repository' | 'team'; id: string }
  | { kind: 'system' };
const route = (scope: WebhookScope, hook = '') => {
  const group = scope.kind === 'repository' ? 'repos' : 'teams';
  const base = scope.kind === 'system'
    ? '/api/v1/admin/system-hooks'
    : `/api/v1/${group}/${encodeURIComponent(scope.id)}/webhooks`;
  return `${base}${hook ? `/${encodeURIComponent(hook)}` : ''}`;
};

export async function listWebhooks(scope: WebhookScope) {
  return z.object({ items: z.array(endpoint), events: z.array(z.string()), delivery_pause_reason: pauseReason }).parse(await requestJson(route(scope), { cache: 'no-store' }));
}

export async function addWebhook(scope: WebhookScope, url: string, secret: string, events: string[]) {
  return endpoint.parse(await requestJson(route(scope), {
    method: 'POST', headers: mutationHeaders(), body: JSON.stringify({ url, secret, events }),
  }));
}

export async function listWebhookDeliveries(scope: WebhookScope, hook: string) {
  return z.object({ items: z.array(delivery), delivery_pause_reason: pauseReason }).parse(await requestJson(`${route(scope, hook)}/deliveries`, { cache: 'no-store' }));
}

export async function pingWebhook(scope: WebhookScope, hook: string) {
  await requestJson(`${route(scope, hook)}/ping`, { method: 'POST', headers: mutationHeaders() });
}

export async function removeWebhook(scope: WebhookScope, hook: string) {
  await requestJson(route(scope, hook), { method: 'DELETE', headers: mutationHeaders() });
}

export async function updateWebhookEvents(scope: WebhookScope, hook: string, events: string[]) {
  return endpoint.parse(await requestJson(route(scope, hook), {
    method: 'PATCH', headers: mutationHeaders(), body: JSON.stringify({ events }),
  }));
}

export async function retryWebhookDelivery(scope: WebhookScope, hook: string, deliveryId: string) {
  await requestJson(`${route(scope, hook)}/deliveries/${encodeURIComponent(deliveryId)}/retry`, {
    method: 'POST', headers: mutationHeaders(),
  });
}
