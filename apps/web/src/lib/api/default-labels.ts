import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const labelSchema = z.object({
  id: z.uuid(),
  name: z.string(),
  color: z.string().regex(/^#[0-9a-f]{6}$/),
  description: z.string(),
});

export type DefaultLabel = z.infer<typeof labelSchema>;
export type DefaultLabelInput = Omit<DefaultLabel, 'id'>;

const route = '/api/v1/admin/default-labels';
const entry = (id: string): string => `${route}/${encodeURIComponent(id)}`;

export async function listDefaultLabels(signal?: AbortSignal): Promise<DefaultLabel[]> {
  return z.array(labelSchema).parse(await requestJson(route, { signal }));
}

export async function saveDefaultLabel(value: DefaultLabelInput, id?: string): Promise<DefaultLabel> {
  return labelSchema.parse(await requestJson(id ? entry(id) : route, {
    method: id ? 'PUT' : 'POST',
    headers: mutationHeaders(),
    body: JSON.stringify(value),
  }));
}

export async function deleteDefaultLabel(id: string): Promise<void> {
  await requestJson(entry(id), { method: 'DELETE', headers: mutationHeaders() });
}
