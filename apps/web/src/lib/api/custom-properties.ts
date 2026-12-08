import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const repositoryProperty = z.object({
  name: z.string().min(1).max(40),
  value: z.union([z.string(), z.number(), z.boolean()]),
});

const repositoryProperties = z.object({
  revision: z.string().regex(/^[0-9a-f]{64}$/),
  properties: z.array(repositoryProperty).max(20),
});

export type RepositoryProperty = z.infer<typeof repositoryProperty>;
export type RepositoryProperties = z.infer<typeof repositoryProperties>;

const path = (id: string): string => `/api/v1/repos/${encodeURIComponent(id)}/custom-properties`;

export async function fetchRepositoryProperties(id: string, signal?: AbortSignal): Promise<RepositoryProperties> {
  return repositoryProperties.parse(await requestJson(path(id), { cache: 'no-store', signal }));
}

export async function saveRepositoryProperties(id: string, snapshot: RepositoryProperties): Promise<RepositoryProperties> {
  return repositoryProperties.parse(await requestJson(path(id), {
    method: 'PUT',
    headers: mutationHeaders(),
    body: JSON.stringify(snapshot),
  }));
}
