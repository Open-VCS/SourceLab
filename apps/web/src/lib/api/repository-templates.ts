import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { repositoryEndpoint } from './repository-endpoint';
import { requestJson } from './request';

const generation = z.union([z.literal(''), z.uuid()]);
const templateSharing = z.object({
  enabled: z.boolean(), generation, available: z.boolean(), read_only: z.boolean(),
});
export type RepositoryTemplateSharing = z.infer<typeof templateSharing>;

export const repositoryTemplatePinSchema = z.object({
  repository_id: z.uuid(),
  native_id: z.string().regex(/^[a-f0-9]{32}$/),
  generation: z.uuid(),
  branch: z.string().regex(/^[a-f0-9]{32}$/),
  revision: z.string().regex(/^[a-f0-9]{64}$/),
});
export type RepositoryTemplatePin = z.infer<typeof repositoryTemplatePinSchema>;
const templateSource = repositoryTemplatePinSchema.extend({ owner: z.string().min(1), slug: z.string().min(1) });
export type RepositoryTemplateSource = z.infer<typeof templateSource>;

const repositoryTemplatePage = z.object({
  items: z.array(z.object({ id: z.uuid(), owner: z.string().min(1), slug: z.string().min(1) })),
  next_after: z.string().nullable(),
});
export type RepositoryTemplatePage = z.infer<typeof repositoryTemplatePage>;

export async function searchRepositoryTemplates(query: string, after: string, signal?: AbortSignal): Promise<RepositoryTemplatePage> {
  const params = new URLSearchParams({ q: query });
  if (after) params.set('after', after);
  return repositoryTemplatePage.parse(await requestJson('/api/v1/repository-templates?' + params, { cache: 'no-store', signal }));
}

export async function fetchRepositoryTemplate(id: string, signal?: AbortSignal): Promise<RepositoryTemplateSource> {
  const repoID = z.uuid().parse(id);
  const result = templateSource.parse(await requestJson(repositoryEndpoint(repoID, 'template'), { cache: 'no-store', signal }));
  if (result.repository_id !== repoID) throw Error('The template response did not match the repository.');
  return result;
}

export async function fetchRepositoryTemplateSharing(id: string, signal?: AbortSignal): Promise<RepositoryTemplateSharing> {
  return templateSharing.parse(await requestJson(repositoryEndpoint(id, 'template-sharing'), { cache: 'no-store', signal }));
}

export async function saveRepositoryTemplateSharing(id: string, enabled: boolean, expected: string): Promise<RepositoryTemplateSharing> {
  return templateSharing.parse(await requestJson(repositoryEndpoint(id, 'template-sharing'), {
    method: 'PUT', cache: 'no-store', headers: mutationHeaders(),
    body: JSON.stringify({ enabled, generation: generation.parse(expected) }),
  }));
}
