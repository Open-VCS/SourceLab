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
  return requestJson(`${path}/${mode}`, {
    method: 'POST',
    headers: mutationHeaders(),
    body: JSON.stringify(request),
    cache: 'no-store',
    fallbackMessage: 'External authentication could not be completed.',
    createError: (message, code) =>
      new ExternalAuthError(message, code === 'mfa_required' || code === 'mfa_invalid'),
  });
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
