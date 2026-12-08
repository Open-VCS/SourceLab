import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const schema = z.object({
  exists: z.boolean(),
  replacement: z.string(),
  can_suggest: z.boolean(),
  can_apply: z.boolean(),
  applied_revision: z.string(),
});

export type ReviewSuggestion = z.infer<typeof schema>;
const route = (pull: string, thread: string) =>
  `/api/v1/user/work/pulls/${encodeURIComponent(pull)}/review-threads/${encodeURIComponent(thread)}/suggestion`;

export async function fetchReviewSuggestion(pull: string, thread: string): Promise<ReviewSuggestion> {
  return schema.parse(await requestJson(route(pull, thread), { cache: 'no-store' }));
}

export async function createReviewSuggestion(pull: string, thread: string, replacement: string): Promise<ReviewSuggestion> {
  return schema.parse(await requestJson(route(pull, thread), {
    method: 'POST', headers: mutationHeaders(), body: JSON.stringify({ replacement }),
  }));
}

export async function applyReviewSuggestion(pull: string, thread: string): Promise<ReviewSuggestion> {
  return schema.parse(await requestJson(`${route(pull, thread)}/apply`, { method: 'POST', headers: mutationHeaders() }));
}
