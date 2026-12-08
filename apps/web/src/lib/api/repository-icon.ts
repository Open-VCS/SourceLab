import { z } from 'zod';

import { mutationHeaders } from './csrf';
import { requestJson } from './request';

export const repositoryIconVersionSchema = z.string().regex(/^[0-9a-f]{64}$/);
const iconResult = z.object({
  icon_version: z.union([repositoryIconVersionSchema, z.literal('')]),
});

function iconPath(repositoryId: string): string {
  return `/api/v1/repos/${encodeURIComponent(repositoryId)}/icon`;
}

export function repositoryIconURL(repositoryId: string, version: string): string {
  return `${iconPath(repositoryId)}?v=${encodeURIComponent(version)}`;
}

export async function saveRepositoryIcon(repositoryId: string, icon: string): Promise<string> {
  const result = await requestJson(iconPath(repositoryId), {
    method: 'PUT', headers: mutationHeaders(), body: JSON.stringify({ icon }), errorLabel: 'Repository icon API',
  });
  return iconResult.parse(result).icon_version;
}

export async function resetRepositoryIcon(repositoryId: string): Promise<void> {
  const result = await requestJson(iconPath(repositoryId), {
    method: 'DELETE', headers: mutationHeaders(), errorLabel: 'Repository icon API',
  });
  iconResult.parse(result);
}
