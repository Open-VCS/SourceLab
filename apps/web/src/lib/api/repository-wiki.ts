import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const wikiSchema = z.object({
  state: z.enum(['not_created', 'preparing', 'active', 'disabled']),
  can_create: z.boolean(),
  can_edit: z.boolean().default(false),
  can_manage: z.boolean(),
  markdown: z.string(),
  revision: z.string(),
  lore_url: z.string(),
  path: z.string().default('Home.md'),
  pages: z.array(z.string()).max(200).default([]),
  index_limited: z.boolean().default(false),
});
const createdSchema = z.object({
  path: z.literal('Home.md'),
  revision: z.string().regex(/^[0-9a-f]{64}$/),
  lore_url: z.string().optional(),
});

export type WikiHome = z.infer<typeof wikiSchema>;
const path = (id: string) => `/api/v1/repos/${encodeURIComponent(id)}/wiki`;

function pagePath(id: string, page: string) {
  return page === 'Home.md' ? path(id) : `${path(id)}?${new URLSearchParams({ page })}`;
}

export async function getWikiPage(id: string, page: string, signal?: AbortSignal) {
  return wikiSchema.parse(await requestJson(pagePath(id, page), { signal, cache: 'no-store' }));
}

export async function createWikiHome(id: string, markdown: string) {
  return createdSchema.parse(await requestJson(path(id), {
    method: 'POST', headers: mutationHeaders(), body: JSON.stringify({ markdown }),
  }));
}

export async function updateWikiPage(id: string, page: string, markdown: string, expectedRevision: string) {
  return createdSchema.pick({ revision: true }).parse(await requestJson(pagePath(id, page), {
    method: 'PUT',
    headers: mutationHeaders(),
    body: JSON.stringify({ markdown, expected_revision: expectedRevision }),
  }));
}


export async function setWikiEnabled(id: string, enabled: boolean) {
  await requestJson(path(id), {
    method: 'PATCH', headers: mutationHeaders(), body: JSON.stringify({ enabled }),
  });
}

export function wikiAttachmentHref(repository: string, path: string, revision: string): string {
  return `/api/v1/repos/${encodeURIComponent(repository)}/wiki-attachment?${new URLSearchParams({ path, revision })}`;
}
