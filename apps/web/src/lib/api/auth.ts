import { z } from 'zod';

import { readCsrfToken } from './csrf';
import { readWithDeadline } from './read-deadline';

// ---------------------------------------------------------------------------
// Response schemas – validated at the API boundary, never trusted raw
// ---------------------------------------------------------------------------

export const userProfileSchema = z.object({
  id: z.string().uuid(),
  username: z.string().min(1),
  email: z.string().email(),
  // Optional for compatibility with older deployments that predate instance
  // administration; the current backend always returns it on /auth/me.
  is_admin: z.boolean().optional(),
  created_at: z.string().optional(),
});

export type UserProfile = z.infer<typeof userProfileSchema>;

export const authResponseSchema = z.object({
  user: userProfileSchema,
});

export type AuthResponse = z.infer<typeof authResponseSchema>;

/**
 * Server error envelope: `{ error: string }`.
 *
 * The Actix `AppError` handler emits this shape for all domain errors.
 */
export class AuthRequestError extends Error {
  constructor(message: string, public readonly code?: string) { super(message); }
}

export const authErrorSchema = z.object({
  code: z.string().optional(),
  error: z.string().min(1),
});

export type AuthError = z.infer<typeof authErrorSchema>;

export const loreScopeSchema = z.enum(['lore:read', 'lore:write']);
export type LoreScope = z.infer<typeof loreScopeSchema>;
export const loreTokenMetadataSchema = z.object({
  id: z.string().uuid(),
  name: z.string().min(1),
  scopes: z.string().min(1),
  expires_at: z.string().min(1),
  created_at: z.string().min(1),
  last_used_at: z.string().nullable().optional(),
  revoked_at: z.string().nullable().optional(),
});
export const loreTokenSchema = z.object({ token: z.string().min(1), expires_at: z.string().min(1) });
export const managedLoreTokenSchema = z.object({
  id: z.string().uuid(),
  name: z.string().min(1),
  token: z.string().min(1),
  scopes: z.string().min(1),
  expires_at: z.string().min(1),
  remote_url: z.string().min(1),
  // Additive field: older deployments may omit the advertised auth URL.
  auth_url: z.string().min(1).optional(),
});

export type LoreTokenMetadata = z.infer<typeof loreTokenMetadataSchema>;
export type ManagedLoreToken = z.infer<typeof managedLoreTokenSchema>;
export type LoreToken = z.infer<typeof loreTokenSchema>;

// ---------------------------------------------------------------------------
// Parse helpers
// ---------------------------------------------------------------------------

export const parseUserProfile = (payload: unknown): UserProfile =>
  userProfileSchema.parse(payload);

export const parseAuthResponse = (payload: unknown): AuthResponse =>
  authResponseSchema.parse(payload);

export const parseLoreToken = (payload: unknown): LoreToken => loreTokenSchema.parse(payload);
export const parseLoreTokenMetadata = (payload: unknown): LoreTokenMetadata =>
  loreTokenMetadataSchema.parse(payload);
export const parseLoreTokenList = (payload: unknown): LoreTokenMetadata[] =>
  z.array(loreTokenMetadataSchema).parse(payload);

// ---------------------------------------------------------------------------
// CSRF cookie reader
// ---------------------------------------------------------------------------

export { readCsrfToken } from './csrf';
/**
 * Auth backend paths live at `/api/v1/auth/*`.
 *
 * In dev the Vite proxy forwards `/api/*` → backend `/api/*` (no rewrite).
 * In prod the backend serves everything from the same origin.
 * No client-side prefix is needed — the paths are absolute.
 */

interface RequestOptions extends RequestInit {
  /** When true, parse JSON regardless of status; let caller decide. */
  allowNonOk?: boolean;
  /** When true, return the raw Response instead of parsing JSON. */
  rawResponse?: boolean;
}

const requestJson = async (
  path: string,
  options: RequestOptions = {},
): Promise<unknown> => {
  const { allowNonOk = false, rawResponse = false, ...init } = options;
  const response = await fetch(path, {
    credentials: 'same-origin',
    ...init,
    headers: {
      'Content-Type': 'application/json',
      ...init.headers,
    },
  });

  if (rawResponse) {
    return response;
  }

  if (!response.ok && !allowNonOk) {
    const body = await response.json().catch(() => null);
    const parsed = authErrorSchema.safeParse(body);
    throw new AuthRequestError(
      parsed.success
        ? parsed.data.error
        : `Auth API returned ${response.status}`,
      parsed.success ? parsed.data.code : undefined,
    );
  }

  // 204 No Content has no body to parse
  if (response.status === 204) {
    return undefined;
  }

  return response.json();
};

// ---------------------------------------------------------------------------
// Public API functions
// ---------------------------------------------------------------------------

/** POST /api/v1/auth/register */
export const register = async (
  username: string,
  email: string,
  password: string,
  inviteCode?: string,
): Promise<AuthResponse> => {
  const payload = await requestJson('/api/v1/auth/register', {
    method: 'POST',
    body: JSON.stringify({ username, email, password, ...(inviteCode ? { invite_code: inviteCode } : {}) }),
  });
  return parseAuthResponse(payload);
};

/** POST /api/v1/auth/login */
export const login = async (
  email: string,
  password: string,
  proof?: string,
): Promise<AuthResponse> => {
  const payload = await requestJson('/api/v1/auth/login', {
    method: 'POST',
    body: JSON.stringify({ email, password, ...(proof ? { mfa_code: proof } : {}) }),
  });
  return parseAuthResponse(payload);
};

const factorStatus = z.object({ enabled: z.boolean(), enrollment_available: z.boolean() });
const factorSetup = z.object({ secret: z.string().regex(/^[A-Z2-7]{32}$/), uri: z.string().startsWith('otpauth://totp/'), expires_at: z.iso.datetime() });
const recovery = z.object({ recovery_codes: z.array(z.string().regex(/^[a-f0-9]{8}(?:-[a-f0-9]{8}){3}$/)).length(10) });
export type FactorStatus = z.infer<typeof factorStatus>;
export type FactorSetup = z.infer<typeof factorSetup>;
export const loadTOTP = async () => factorStatus.parse(await requestJson('/api/v1/auth/totp'));
const factorAction = (action: 'setup' | 'confirm' | 'disable', password: string, code?: string) => {
  const csrf = readCsrfToken();
  return requestJson(`/api/v1/auth/totp/${action}`, { method: 'POST',
    body: JSON.stringify({ password, code }), headers: csrf ? { 'X-CSRF-Token': csrf } : {} });
};
export const beginTOTP = async (password: string) => factorSetup.parse(await factorAction('setup', password));
export const confirmTOTP = async (password: string, code: string) => recovery.parse(await factorAction('confirm', password, code)).recovery_codes;
export const disableTOTP = async (password: string, code: string) => { await factorAction('disable', password, code); };

/** POST /api/v1/auth/logout – sends CSRF header read from cookie */
export const logout = async (): Promise<void> => {
  const csrfToken = readCsrfToken();
  await requestJson('/api/v1/auth/logout', {
    method: 'POST',
    body: '{}',
    headers: csrfToken ? { 'X-CSRF-Token': csrfToken } : {},
  });
};

/** GET /api/v1/auth/me – returns { user: UserProfile } when session is valid */
export const fetchCurrentUser = async (): Promise<UserProfile> => {
  const payload = await readWithDeadline(
    (signal) => requestJson('/api/v1/auth/me', { allowNonOk: true, signal }),
    'VersionLab did not respond to the session check.',
  );
  // Backend returns { user: { id, username, email, created_at } }
  return parseAuthResponse(payload).user;
};

export const createLoreToken = async (
  name: string,
  scopes: string,
  expiresInDays: 30 | 90 | 365,
): Promise<ManagedLoreToken> => {
  const csrfToken = readCsrfToken();
  const payload = await requestJson('/api/v1/auth/lore-tokens', {
    method: 'POST',
    body: JSON.stringify({ name, scopes, expires_in_days: expiresInDays }),
    headers: csrfToken ? { 'X-CSRF-Token': csrfToken } : {},
  });
  return managedLoreTokenSchema.parse(payload);
};

export const mintLoreToken = async (): Promise<LoreToken> => {
  const csrfToken = readCsrfToken();
  const payload = await requestJson('/api/v1/auth/lore-token', {
    method: 'POST', body: '{}', headers: csrfToken ? { 'X-CSRF-Token': csrfToken } : {},
  });
  return parseLoreToken(payload);
};

export const listLoreTokens = async (): Promise<LoreTokenMetadata[]> => {
  const payload = await requestJson('/api/v1/auth/lore-tokens');
  return parseLoreTokenList(payload);
};

export const revokeLoreToken = async (id: string): Promise<void> => {
  const csrfToken = readCsrfToken();
  await requestJson(`/api/v1/auth/lore-tokens/${encodeURIComponent(id)}`, {
    method: 'DELETE',
    headers: csrfToken ? { 'X-CSRF-Token': csrfToken } : {},
  });
};

const credentialStatusSchema = z.object({ has_local_password: z.boolean(), requires_factor: z.boolean() });
export type AccountCredentialStatus = z.infer<typeof credentialStatusSchema>;
export type AccountCredentialChange = { current_password: string; code?: string } &
  ({ email: string; new_password?: never } | { email?: never; new_password: string });

export async function fetchAccountCredentialStatus(): Promise<AccountCredentialStatus> {
  const payload = await readWithDeadline(
    (signal) => requestJson('/api/v1/auth/credentials', { signal }),
    'VersionLab did not respond to the account security check.',
  );
  return credentialStatusSchema.parse(payload);
}

export async function updateAccountCredentials(input: AccountCredentialChange): Promise<UserProfile> {
  const csrf = readCsrfToken();
  return parseAuthResponse(await requestJson('/api/v1/auth/credentials', {
    method: 'PATCH',
    headers: csrf ? { 'X-CSRF-Token': csrf } : {},
    body: JSON.stringify(input),
  })).user;
}
