import { z } from 'zod';

// ---------------------------------------------------------------------------
// Response schemas – validated at the API boundary, never trusted raw
// ---------------------------------------------------------------------------

export const userProfileSchema = z.object({
  id: z.string().uuid(),
  username: z.string().min(1),
  email: z.string().email(),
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
export const authErrorSchema = z.object({
  error: z.string().min(1),
});

export type AuthError = z.infer<typeof authErrorSchema>;

// ---------------------------------------------------------------------------
// Parse helpers
// ---------------------------------------------------------------------------

export const parseUserProfile = (payload: unknown): UserProfile =>
  userProfileSchema.parse(payload);

export const parseAuthResponse = (payload: unknown): AuthResponse =>
  authResponseSchema.parse(payload);

// ---------------------------------------------------------------------------
// CSRF cookie reader
// ---------------------------------------------------------------------------

const CSRF_COOKIE_NAME = 'sourcelab_csrf';

/**
 * Read the CSRF synchronizer token from the non-HttpOnly cookie.
 * Returns `undefined` when the cookie is absent (e.g. not yet authenticated).
 */
export const readCsrfToken = (): string | undefined => {
  if (typeof document === 'undefined') return undefined;
  const match = document.cookie
    .split('; ')
    .find((pair) => pair.startsWith(`${CSRF_COOKIE_NAME}=`));
  return match?.split('=').slice(1).join('=');
};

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
    throw new Error(
      parsed.success
        ? parsed.data.error
        : `Auth API returned ${response.status}`,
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
): Promise<AuthResponse> => {
  const payload = await requestJson('/api/v1/auth/register', {
    method: 'POST',
    body: JSON.stringify({ username, email, password }),
  });
  return parseAuthResponse(payload);
};

/** POST /api/v1/auth/login */
export const login = async (
  email: string,
  password: string,
): Promise<AuthResponse> => {
  const payload = await requestJson('/api/v1/auth/login', {
    method: 'POST',
    body: JSON.stringify({ email, password }),
  });
  return parseAuthResponse(payload);
};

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
  const payload = await requestJson('/api/v1/auth/me', { allowNonOk: true });
  // Backend returns { user: { id, username, email, created_at } }
  return parseAuthResponse(payload).user;
};
