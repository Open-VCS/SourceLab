import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestErrorWithStatus, requestJson } from './request';

const bot = z.object({
  id: z.uuid(), name: z.string(), label_id: z.uuid(),
  created_at: z.int().positive(), expires_at: z.int().positive(), revoked_at: z.int().nonnegative(),
});
const listing = z.object({ items: z.array(bot), can_create: z.boolean(), read_only: z.boolean(), max_expiry_days: z.int().positive() });
const issued = bot.extend({ token: z.string().startsWith('sl_issue_bot_') });
const endpoint = (repo: string) => `/api/v1/repos/${encodeURIComponent(repo)}/label-bots`;

export type LabelBot = z.infer<typeof bot>;
export type LabelBotListing = z.infer<typeof listing>;
export type NewLabelBot = z.infer<typeof issued>;

export async function listLabelBots(repo: string, signal?: AbortSignal): Promise<LabelBotListing> {
  return listing.parse(await requestJson(endpoint(repo), { cache: 'no-store', signal, createError: requestErrorWithStatus }));
}

export async function createLabelBot(repo: string, name: string, labelId: string, days: number, signal?: AbortSignal): Promise<NewLabelBot> {
  return issued.parse(await requestJson(endpoint(repo), {
    method: 'POST', headers: mutationHeaders(), cache: 'no-store', signal, createError: requestErrorWithStatus,
    body: JSON.stringify({ name, label_id: labelId, expires_in_days: days }),
  }));
}

export async function revokeLabelBot(repo: string, id: string, signal?: AbortSignal): Promise<void> {
  await requestJson(`${endpoint(repo)}/${encodeURIComponent(id)}`, {
    method: 'DELETE', headers: mutationHeaders(), cache: 'no-store', signal, createError: requestErrorWithStatus,
  });
}
