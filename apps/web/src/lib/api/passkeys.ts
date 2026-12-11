import { z } from 'zod';
import { AuthRequestError, authErrorSchema, authResponseSchema } from './auth';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const root = '/api/v1/auth/passkeys';
const statusSchema = z.object({ enabled: z.boolean(), origin: z.string().optional() });
const optionsSchema = z.object({ publicKey: z.record(z.string(), z.unknown()) });
const recordSchema = z.object({
  id: z.string().regex(/^[a-f0-9]{64}$/),
  name: z.string().min(1),
  rp_id: z.string().min(1),
  enrolled_at: z.int().positive(),
  last_used_at: z.int().nonnegative(),
});

export type Passkey = z.infer<typeof recordSchema>;
export type PasskeyStatus = z.infer<typeof statusSchema>;
export type PasskeyProof = { current_password: string; code?: string; name?: string };

export async function readPasskeyStatus(): Promise<PasskeyStatus> {
  return statusSchema.parse(await requestJson(`${root}/status`, { cache: 'no-store' }));
}

export function passkeyBrowserAvailable(origin?: string): boolean {
  return typeof window !== 'undefined' && window.isSecureContext && origin === window.location.origin &&
    typeof PublicKeyCredential !== 'undefined' &&
    typeof PublicKeyCredential.parseCreationOptionsFromJSON === 'function' &&
    typeof PublicKeyCredential.parseRequestOptionsFromJSON === 'function' &&
    typeof PublicKeyCredential.prototype.toJSON === 'function';
}

async function post(path: string, body: object, signedIn = false) {
  const response = await requestJson(`${root}${path}`, {
    method: 'POST', headers: signedIn ? mutationHeaders() : undefined,
    body: JSON.stringify(body), rawResponse: true,
  });
  if (!(response instanceof Response)) throw new Error('Invalid passkey response.');
  if (response.status === 204) return undefined;
  const data: unknown = await response.json().catch(() => undefined);
  if (!response.ok) {
    const parsed = authErrorSchema.safeParse(data);
    throw parsed.success ? new AuthRequestError(parsed.data.error, parsed.data.code)
      : new AuthRequestError('Could not complete the passkey request.');
  }
  return data;
}

export async function listPasskeys(): Promise<Passkey[]> {
  return z.object({ items: z.array(recordSchema) }).parse(await requestJson(root, { cache: 'no-store' })).items;
}

export async function enrollPasskey(proof: PasskeyProof): Promise<Passkey> {
  const { publicKey } = optionsSchema.parse(await post('/enroll/start', proof, true));
  // The platform parser validates and decodes the WebAuthn JSON shape.
  const key = await navigator.credentials.create({
    publicKey: PublicKeyCredential.parseCreationOptionsFromJSON(publicKey as unknown as PublicKeyCredentialCreationOptionsJSON),
  });
  if (!(key instanceof PublicKeyCredential)) throw new Error('Passkey creation was cancelled.');
  return recordSchema.parse(await post('/enroll/finish', { credential: key.toJSON() }, true));
}

export async function removePasskey(id: string, proof: PasskeyProof): Promise<void> {
  await post(`/${encodeURIComponent(id)}/remove`, proof, true);
}

export async function requestPasskeyAssertion(): Promise<PublicKeyCredential> {
  const { publicKey } = optionsSchema.parse(await post('/login/start', {}));
  const key = await navigator.credentials.get({
    publicKey: PublicKeyCredential.parseRequestOptionsFromJSON(publicKey as unknown as PublicKeyCredentialRequestOptionsJSON),
  });
  if (!(key instanceof PublicKeyCredential)) throw new Error('Passkey sign-in was cancelled.');
  return key;
}

export async function finishPasskeyLogin(key: PublicKeyCredential, code?: string) {
  return authResponseSchema.parse(await post('/login/finish', { credential: key.toJSON(), code }));
}
