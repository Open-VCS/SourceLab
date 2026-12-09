import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const path = '/api/v1/auth/oidc';
const oidcStatus = z.object({
  enabled: z.boolean(),
  linked: z.boolean(),
  pending: z.enum(['sign_in', 'link']).optional(),
});

export type WebOIDCStatus = z.infer<typeof oidcStatus>;

export class ExternalAuthError extends Error {
  constructor(message: string, readonly factorRequired: boolean) { super(message); }
}

export async function webOIDCStatus(signal?: AbortSignal): Promise<WebOIDCStatus> {
  return oidcStatus.parse(await requestJson(path, { cache: 'no-store', signal, errorLabel: 'External sign-in' }));
}

async function change(mode: 'start' | 'complete' | 'unlink', request: Record<string, string>): Promise<unknown> {
  const response = await fetch(`${path}/${mode}`, {
    method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json', ...mutationHeaders() }, body: JSON.stringify(request), cache: 'no-store',
  });
  if (response.status === 204) return undefined;
  const result: unknown = await response.json().catch(() => null);
  if (!response.ok) {
    const error = z.object({ error: z.string(), code: z.string().optional() }).safeParse(result);
    throw new ExternalAuthError(error.success ? error.data.error : 'External authentication could not be completed.',
      error.success && (error.data.code === 'mfa_required' || error.data.code === 'mfa_invalid'));
  }
  return result;
}

export async function startWebOIDC(action: 'sign_in' | 'link', password = '', factor = ''): Promise<string> {
  const output = z.object({ authorization_url: z.url() }).parse(await change('start', { action, password, factor }));
  if (new URL(output.authorization_url).protocol !== 'https:') throw new Error('External provider must use HTTPS.');
  return output.authorization_url;
}

export async function finishWebOIDC(action: 'sign_in' | 'link', factor = '') {
  await change('complete', { action, factor });
}

export async function unlinkWebOIDC(password: string, factor: string) {
  await change('unlink', { password, factor });
}
