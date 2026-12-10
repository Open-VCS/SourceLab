import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { readWithDeadline } from './read-deadline';
import { requestJson } from './request';

const endpoint = '/api/v1/admin/users';
const accountSchema = z.object({
  id: z.uuid(),
  username: z.string(),
  display_name: z.string().default(''),
  email: z.string(),
  is_admin: z.boolean(),
  suspended: z.boolean(),
  owned_repository_count: z.number().int().nonnegative(),
  created_at: z.string(),
});
const listSchema = z.object({
  users: z.array(accountSchema),
  total: z.number().int().nonnegative(),
  page: z.number().int().positive(),
  per_page: z.number().int().positive(),
});

export type AdminAccount = z.infer<typeof accountSchema>;
export type AdminAccountPage = z.infer<typeof listSchema>;
type NewAccount = { username: string; email: string; password: string; is_admin: boolean };

export async function listAdminUsers(query: string, page: number, signal: AbortSignal): Promise<AdminAccountPage> {
  const params = new URLSearchParams({ query, page: String(page), per_page: '25' });
  return listSchema.parse(await readWithDeadline((deadline) => requestJson(`${endpoint}?${params}`, {
    cache: 'no-store', signal: AbortSignal.any([signal, deadline]), errorLabel: 'Users API',
  }), 'The users directory did not respond. Try again.'));
}

export async function createAdminUser(input: NewAccount): Promise<AdminAccount> {
  return accountSchema.parse(await requestJson(endpoint, {
    method: 'POST', headers: mutationHeaders(), body: JSON.stringify(input), errorLabel: 'Users API',
  }));
}

export async function updateAdminUser(id: string, changes: { suspended: boolean } | { is_admin: boolean }): Promise<void> {
  await requestJson(`${endpoint}/${encodeURIComponent(id)}`, {
    method: 'PATCH', headers: mutationHeaders(), body: JSON.stringify(changes), errorLabel: 'Users API',
  });
}

export async function deleteAdminUser(id: string, confirmation: string, password: string, code: string): Promise<void> {
  await requestJson(`${endpoint}/${encodeURIComponent(id)}`, {
    method: 'DELETE', headers: mutationHeaders(), body: JSON.stringify({ confirmation, current_password: password, code }), errorLabel: 'Users API',
  });
}

export async function setAdminUserDisplayName(id: string, display_name: string): Promise<void> {
  await requestJson(`${endpoint}/${encodeURIComponent(id)}/display-name`, {
    method: 'PATCH', headers: mutationHeaders(), body: JSON.stringify({ display_name }), errorLabel: 'Users API',
  });
}
