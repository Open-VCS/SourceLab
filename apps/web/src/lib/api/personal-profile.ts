import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { repositoryIconVersionSchema } from './repository-icon';
import { readWithDeadline } from './read-deadline';
import { requestJson, requestOptionalJson } from './request';

const content = z.object({
  display_name: z.string(),
  bio: z.string(),
  readme: z.string(),
  published: z.boolean(),
});
const schema = content.extend({
  username: z.string().min(1),
  joined: z.string().optional(),
  repositories: z.array(z.object({
    id: z.uuid(),
    slug: z.string().min(1),
    description: z.string(),
    visibility: z.string(),
    archived: z.boolean(),
    icon_version: repositoryIconVersionSchema.optional(),
  })),
});

export type ProfileContent = z.infer<typeof content>;
export type PersonalProfile = z.infer<typeof schema>;

export async function fetchPersonalProfile(username?: string): Promise<PersonalProfile | null> {
  const path = username ? `/api/v1/users/${encodeURIComponent(username)}/profile` : '/api/v1/user/profile';
  return readWithDeadline(async (signal) => {
    const payload = await requestOptionalJson(path, 'Unable to load the profile.', signal);
    return payload === undefined ? null : schema.parse(payload);
  }, 'SourceLab did not respond to the profile lookup.');
}

export async function savePersonalProfile(value: ProfileContent): Promise<ProfileContent> {
  return content.parse(await requestJson('/api/v1/user/profile', {
    method: 'PUT',
    headers: mutationHeaders(),
    body: JSON.stringify(value),
    errorLabel: 'Profile API',
  }));
}
