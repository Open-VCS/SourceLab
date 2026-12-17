import { z } from 'zod';

import { mutationHeaders } from './csrf';
import { readWithDeadline } from './read-deadline';
import { apiErrorSchema, requestJson, type RequestOptions } from './request';

// ---------------------------------------------------------------------------
// Response schemas – validated at the API boundary, never trusted raw
// ---------------------------------------------------------------------------

export const appearanceSchema = z.object({
  theme: z.string(),
  scheme: z.enum(['', 'system', 'dark', 'light']),
  motion: z.enum(['', 'full', 'reduced', 'disabled']),
});
export type Appearance = z.infer<typeof appearanceSchema>;
export async function saveAppearance(value: Appearance) {
  return appearanceSchema.parse(
    await requestJson('/api/v1/user/appearance', {
      method: 'PUT',
      headers: mutationHeaders(),
      body: JSON.stringify(value),
    }),
  );
}

export const userProfileSchema = z.object({
  appearance: appearanceSchema.optional(),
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
  constructor(
    message: string,
    public readonly code?: string,
  ) {
    super(message);
  }
}

export const authErrorSchema = apiErrorSchema;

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
export const loreTokenSchema = z.object({
  token: z.string().min(1),
  expires_at: z.string().min(1),
});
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

export const parseLoreToken = (payload: unknown): LoreToken =>
  loreTokenSchema.parse(payload);
export const parseLoreTokenMetadata = (payload: unknown): LoreTokenMetadata =>
  loreTokenMetadataSchema.parse(payload);
export const parseLoreTokenList = (payload: unknown): LoreTokenMetadata[] =>
  z.array(loreTokenMetadataSchema).parse(payload);

export { readCsrfToken } from './csrf';

/**
 * Auth backend paths live at `/api/v1/auth/*`.
 *
 * In dev the Vite proxy forwards `/api/*` → backend `/api/*` (no rewrite).
 * In prod the backend serves everything from the same origin.
 * No client-side prefix is needed — the paths are absolute.
 */
const requestAuthJson = (
  path: string,
  options: RequestOptions = {},
): Promise<unknown> =>
  requestJson(path, {
    errorLabel: 'Auth API',
    createError: (message, code) => new AuthRequestError(message, code),
    ...options,
  });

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
  const payload = await requestAuthJson('/api/v1/auth/register', {
    method: 'POST',
    body: JSON.stringify({
      username,
      email,
      password,
      ...(inviteCode ? { invite_code: inviteCode } : {}),
    }),
  });
  return parseAuthResponse(payload);
};

/** POST /api/v1/auth/login */
export const login = async (
  email: string,
  password: string,
  proof?: string,
): Promise<AuthResponse> => {
  const payload = await requestAuthJson('/api/v1/auth/login', {
    method: 'POST',
    body: JSON.stringify({
      email,
      password,
      ...(proof ? { mfa_code: proof } : {}),
    }),
  });
  return parseAuthResponse(payload);
};

const factorStatus = z.object({
  enabled: z.boolean(),
  enrollment_available: z.boolean(),
});
const factorSetup = z.object({
  secret: z.string().regex(/^[A-Z2-7]{32}$/),
  uri: z.string().startsWith('otpauth://totp/'),
  expires_at: z.iso.datetime(),
});
const recovery = z.object({
  recovery_codes: z
    .array(z.string().regex(/^[a-f0-9]{8}(?:-[a-f0-9]{8}){3}$/))
    .length(10),
});
export type FactorStatus = z.infer<typeof factorStatus>;
export type FactorSetup = z.infer<typeof factorSetup>;
export const loadTOTP = async () =>
  factorStatus.parse(await requestAuthJson('/api/v1/auth/totp'));
const factorAction = (
  action: 'setup' | 'confirm' | 'disable',
  password: string,
  code?: string,
) =>
  requestAuthJson(`/api/v1/auth/totp/${action}`, {
    method: 'POST',
    body: JSON.stringify({ password, code }),
    headers: mutationHeaders(),
  });
export const beginTOTP = async (password: string) =>
  factorSetup.parse(await factorAction('setup', password));
export const confirmTOTP = async (password: string, code: string) =>
  recovery.parse(await factorAction('confirm', password, code)).recovery_codes;
export const disableTOTP = async (password: string, code: string) => {
  await factorAction('disable', password, code);
};

/** POST /api/v1/auth/logout – sends CSRF header read from cookie */
export const logout = async (): Promise<void> => {
  await requestAuthJson('/api/v1/auth/logout', {
    method: 'POST',
    body: '{}',
    headers: mutationHeaders(),
  });
};

/** GET /api/v1/auth/me – returns { user: UserProfile } when session is valid */
export const fetchCurrentUser = async (): Promise<UserProfile> => {
  const payload = await readWithDeadline(
    (signal) =>
      requestAuthJson('/api/v1/auth/me', { allowNonOk: true, signal }),
    'SourceLab did not respond to the session check.',
  );
  // Backend returns { user: { id, username, email, created_at } }
  return parseAuthResponse(payload).user;
};

export const createLoreToken = async (
  name: string,
  scopes: string,
  expiresInDays: 30 | 90 | 365,
): Promise<ManagedLoreToken> => {
  const payload = await requestAuthJson('/api/v1/auth/lore-tokens', {
    method: 'POST',
    body: JSON.stringify({ name, scopes, expires_in_days: expiresInDays }),
    headers: mutationHeaders(),
  });
  return managedLoreTokenSchema.parse(payload);
};

export const mintLoreToken = async (): Promise<LoreToken> => {
  const payload = await requestAuthJson('/api/v1/auth/lore-token', {
    method: 'POST',
    body: '{}',
    headers: mutationHeaders(),
  });
  return parseLoreToken(payload);
};

export const listLoreTokens = async (): Promise<LoreTokenMetadata[]> => {
  const payload = await requestAuthJson('/api/v1/auth/lore-tokens');
  return parseLoreTokenList(payload);
};

export const revokeLoreToken = async (id: string): Promise<void> => {
  await requestAuthJson(`/api/v1/auth/lore-tokens/${encodeURIComponent(id)}`, {
    method: 'DELETE',
    headers: mutationHeaders(),
  });
};

const credentialStatusSchema = z.object({
  has_local_password: z.boolean(),
  requires_factor: z.boolean(),
});
export type AccountCredentialStatus = z.infer<typeof credentialStatusSchema>;
export type AccountCredentialChange = {
  current_password: string;
  code?: string;
} & (
  | { email: string; new_password?: never }
  | { email?: never; new_password: string }
);

export async function fetchAccountCredentialStatus(): Promise<AccountCredentialStatus> {
  const payload = await readWithDeadline(
    (signal) => requestAuthJson('/api/v1/auth/credentials', { signal }),
    'SourceLab did not respond to the account security check.',
  );
  return credentialStatusSchema.parse(payload);
}

export async function updateAccountCredentials(
  input: AccountCredentialChange,
): Promise<UserProfile> {
  return parseAuthResponse(
    await requestAuthJson('/api/v1/auth/credentials', {
      method: 'PATCH',
      headers: mutationHeaders(),
      body: JSON.stringify(input),
    }),
  ).user;
}

const emailVerificationRoute = '/api/v1/auth/email-verification';
const emailVerificationSchema = z.object({
  available: z.boolean(),
  verified: z.boolean(),
  pending: z.boolean(),
  reason: z.string().optional(),
});
export type EmailVerification = z.infer<typeof emailVerificationSchema>;

export async function emailVerificationStatus(signal: AbortSignal): Promise<EmailVerification> {
  const payload = await readWithDeadline(
    (deadline) => requestAuthJson(emailVerificationRoute, { signal: AbortSignal.any([deadline, signal]), cache: 'no-store' }),
    'SourceLab did not respond to the email verification check.',
  );
  return emailVerificationSchema.parse(payload);
}

export async function requestEmailVerification(signal: AbortSignal): Promise<EmailVerification> {
  return emailVerificationSchema.parse(await requestAuthJson(emailVerificationRoute + '/request', {
    method: 'POST', headers: mutationHeaders(), body: '{}', signal,
  }));
}

export async function confirmEmailVerification(code: string, signal: AbortSignal): Promise<EmailVerification> {
  return emailVerificationSchema.parse(await requestAuthJson(emailVerificationRoute + '/confirm', {
    method: 'POST', headers: mutationHeaders(), body: JSON.stringify({ code }), signal,
  }));
}
