import { z } from 'zod';
import { publicPullEndpoint } from './public-pull-endpoint';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

export const reviewAnchorSchema = z.object({
  path: z.string(),
  side: z.enum(['base', 'head']),
  start_line: z.number().int().positive(),
  end_line: z.number().int().positive(),
});
const reply = z.object({
  id: z.string(), author_id: z.string().optional(), author: z.string(), body: z.string(), occurred_at: z.string(),
});
const resolution = z.object({ resolved_at: z.string().nullable(), resolved_by: z.string().nullable() });
const thread = reply.extend({
  anchor: reviewAnchorSchema, base_revision: z.string(), head_revision: z.string(), can_resolve: z.boolean(),
  ...resolution.shape,
});
const paginated = { next_offset: z.number().int().nullable() };
const threadPage = z.object({ items: z.array(thread), can_comment: z.boolean(), ...paginated });
const replyPage = z.object({ items: z.array(reply), ...paginated });

export type ReviewAnchor = z.infer<typeof reviewAnchorSchema>;
export type ReviewThread = z.infer<typeof thread>;
export type ReviewReply = z.infer<typeof reply>;

const path = (pull: string, id?: string, publicRepoId?: string) => {
  const detail = publicRepoId ? publicPullEndpoint(publicRepoId, pull) : `/api/v1/user/work/pulls/${encodeURIComponent(pull)}`;
  return `${detail}/review-threads${id ? `/${encodeURIComponent(id)}` : ''}`;
};
const write = (method: 'POST' | 'PATCH', input: object) =>
  ({ method, headers: mutationHeaders(), body: JSON.stringify(input) });

export async function fetchReviewThreads(pull: string, offset = 0, publicRepoId?: string) {
  return threadPage.parse(await requestJson(`${path(pull, undefined, publicRepoId)}?offset=${offset}`, { cache: 'no-store' }));
}

export async function createReviewThread(pull: string, input: { anchor: ReviewAnchor; base_revision: string; head_revision: string; body: string }) {
  return thread.parse(await requestJson(path(pull), write('POST', input)));
}

export async function fetchReviewReplies(pull: string, id: string, offset = 0, publicRepoId?: string) {
  return replyPage.parse(await requestJson(`${path(pull, id, publicRepoId)}/replies?offset=${offset}`, { cache: 'no-store' }));
}

export async function createReviewReply(pull: string, id: string, body: string) {
  return reply.parse(await requestJson(`${path(pull, id)}/replies`, write('POST', { body })));
}

export async function setReviewThreadResolved(pull: string, id: string, resolved: boolean) {
  return resolution.parse(await requestJson(path(pull, id), write('PATCH', { resolved })));
}

const draft = z.object({
  id: z.string(), version: z.string(), body: z.string(),
  anchor: reviewAnchorSchema, base_revision: z.string(), head_revision: z.string(),
});
const draftPage = z.object({
  items: z.array(draft), can_save: z.boolean(),
  can_comment: z.boolean(), can_review: z.boolean(),
});
const publishedDrafts = z.object({ items: z.array(thread) });
export type ReviewDraft = z.infer<typeof draft>;
export type ReviewSubmission = {
  verdict: 'comment' | 'approve' | 'request_changes';
  body: string;
  base_revision: string;
  head_revision: string;
};
const draftsPath = (pull: string) => `/api/v1/user/work/pulls/${encodeURIComponent(pull)}/review-drafts`;

export async function fetchReviewDrafts(pull: string) {
  return draftPage.parse(await requestJson(draftsPath(pull), { cache: 'no-store' }));
}

export async function createReviewDraft(pull: string, input: Omit<ReviewDraft, 'id' | 'version'>) {
  return draft.parse(await requestJson(draftsPath(pull), write('POST', input)));
}

export async function editReviewDraft(pull: string, item: ReviewDraft, body: string) {
  return draft.parse(await requestJson(`${draftsPath(pull)}/${encodeURIComponent(item.id)}`, write('PATCH', { body, version: item.version })));
}

export async function discardReviewDraft(pull: string, id: string) {
  await requestJson(`${draftsPath(pull)}/${encodeURIComponent(id)}`, { method: 'DELETE', headers: mutationHeaders() });
}

export async function publishReviewDrafts(pull: string, items: ReviewDraft[], review?: ReviewSubmission) {
  return publishedDrafts.parse(await requestJson(`${draftsPath(pull)}/publish`, write('POST', {
    drafts: items.map(({ id, version }) => ({ id, version })),
    ...(review ? { review } : {}),
  })));
}
