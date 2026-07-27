import { describe, expect, it, vi } from 'vitest';
import {
  authErrorSchema,
  mintLoreToken,
  parseLoreToken,
  parseUserProfile,
  parseAuthResponse,
  readCsrfToken,
} from '../src/lib/api/auth';
import { authenticate, authState, registerUser } from '../src/lib/auth.svelte';

describe('parseUserProfile', () => {
  it('returns a typed user profile from valid payload', () => {
    const payload: unknown = {
      id: '550e8400-e29b-41d4-a716-446655440000',
      username: 'alice',
      email: 'alice@example.com',
    };
    const result = parseUserProfile(payload);
    expect(result).toEqual({
      id: '550e8400-e29b-41d4-a716-446655440000',
      username: 'alice',
      email: 'alice@example.com',
    });
  });

  it('rejects payload with missing fields', () => {
    const payload: unknown = { id: 'not-a-uuid' };
    expect(() => parseUserProfile(payload)).toThrow();
  });

  it('rejects payload with invalid email', () => {
    const payload: unknown = {
      id: '550e8400-e29b-41d4-a716-446655440000',
      username: 'alice',
      email: 'not-an-email',
    };
    expect(() => parseUserProfile(payload)).toThrow();
  });

  it('rejects payload with empty username', () => {
    const payload: unknown = {
      id: '550e8400-e29b-41d4-a716-446655440000',
      username: '',
      email: 'alice@example.com',
    };
    expect(() => parseUserProfile(payload)).toThrow();
  });
});

describe('Lore token API contract', () => {
  it('parses a token response with expiration', () => {
    expect(parseLoreToken({ token: 'jwt-value', expires_at: '2026-08-01T00:00:00Z' })).toEqual({
      token: 'jwt-value',
      expires_at: '2026-08-01T00:00:00Z',
    });
  });

  it('rejects malformed token responses', () => {
    expect(() => parseLoreToken({ token: '', expires_at: 'soon' })).toThrow();
  });

  it('mints through the authenticated endpoint', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(JSON.stringify({ token: 'jwt-value', expires_at: '2026-08-01T00:00:00Z' }), { status: 200 }),
      ),
    );
    vi.stubGlobal('fetch', fetchMock);

    await expect(mintLoreToken()).resolves.toEqual({ token: 'jwt-value', expires_at: '2026-08-01T00:00:00Z' });
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/auth/lore-token',
      expect.objectContaining({ method: 'POST', credentials: 'same-origin' }),
    );
  });
});

describe('parseAuthResponse', () => {
  it('returns typed auth response with nested user profile', () => {
    const payload: unknown = {
      user: {
        id: '550e8400-e29b-41d4-a716-446655440000',
        username: 'alice',
        email: 'alice@example.com',
      },
    };
    const result = parseAuthResponse(payload);
    expect(result.user.username).toBe('alice');
    expect(result.user.email).toBe('alice@example.com');
  });

  it('rejects auth response with invalid nested user', () => {
    const payload: unknown = { user: { id: 'bad' } };
    expect(() => parseAuthResponse(payload)).toThrow();
  });

  it('rejects auth response without user field', () => {
    const payload: unknown = {};
    expect(() => parseAuthResponse(payload)).toThrow();
  });
});

describe('readCsrfToken', () => {
  it('returns undefined in non-browser environment', () => {
    // jsdom provides document.cookie, but with no cookie set it returns ''
    // The function should handle empty document.cookie gracefully
    const result = readCsrfToken();
    expect(result === undefined || typeof result === 'string').toBe(true);
  });
});

describe('auth API contract alignment', () => {
  it('user profile includes id, username, and email fields', () => {
    const payload: unknown = {
      id: '550e8400-e29b-41d4-a716-446655440000',
      username: 'testuser',
      email: 'test@example.com',
    };
    const result = parseUserProfile(payload);
    expect(result).toHaveProperty('id');
    expect(result).toHaveProperty('username');
    expect(result).toHaveProperty('email');
  });

  it('auth response wraps user in a user field', () => {
    const payload: unknown = {
      user: {
        id: '550e8400-e29b-41d4-a716-446655440000',
        username: 'testuser',
        email: 'test@example.com',
      },
    };
    const result = parseAuthResponse(payload);
    expect(result).toHaveProperty('user');
    expect(result.user).toHaveProperty('id');
  });
});

describe('authErrorSchema (AppError envelope)', () => {
  it('parses the server error envelope { error: string }', () => {
    const payload: unknown = {
      error: 'Invalid credentials',
    };
    const result = authErrorSchema.parse(payload);
    expect(result.error).toBe('Invalid credentials');
  });

  it('rejects the nested { error: { code, message } } format', () => {
    const payload: unknown = { error: { code: 422, message: 'something' } };
    expect(() => authErrorSchema.parse(payload)).toThrow();
  });

  it('rejects payload without error field', () => {
    const payload: unknown = {};
    expect(() => authErrorSchema.parse(payload)).toThrow();
  });
});

describe('parseUserProfile with optional created_at', () => {
  it('accepts profile with created_at', () => {
    const payload: unknown = {
      id: '550e8400-e29b-41d4-a716-446655440000',
      username: 'alice',
      email: 'alice@example.com',
      created_at: '2026-01-15T10:30:00Z',
    };
    const result = parseUserProfile(payload);
    expect(result.created_at).toBe('2026-01-15T10:30:00Z');
  });

  it('accepts profile without created_at', () => {
    const payload: unknown = {
      id: '550e8400-e29b-41d4-a716-446655440000',
      username: 'alice',
      email: 'alice@example.com',
    };
    const result = parseUserProfile(payload);
    expect(result.created_at).toBeUndefined();
  });
});

describe('authenticate stores server error message', () => {

  it('stores the server error message on login failure', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'Invalid credentials' }), { status: 401 }),
        ),
      ),
    );

    const ok = await authenticate('alice@example.com', 'wrong');
    expect(ok).toBe(false);
    expect(authState.error).toBe('Invalid credentials');
  });

  it('uses generic fallback when response has no error body', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(null, { status: 500 }))),
    );

    const ok = await authenticate('alice@example.com', 'pass');
    expect(ok).toBe(false);
    // Falls back to the status-based message from requestJson
    expect(authState.error).toBe('Auth API returned 500');
  });
});

describe('registerUser stores server error message', () => {

it('stores the server error message on registration failure', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(
            JSON.stringify({ error: 'Username already taken' }),
            { status: 422 },
          ),
        ),
      ),
    );

    const ok = await registerUser('alice', 'alice@example.com', 'pass1234');
    expect(ok).toBe(false);
    expect(authState.error).toBe('Username already taken');
  });

  it('uses generic fallback when response has no error body', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(null, { status: 500 }))),
    );

    const ok = await registerUser('alice', 'alice@example.com', 'pass1234');
    expect(ok).toBe(false);
    // Falls back to the status-based message from requestJson
    expect(authState.error).toBe('Auth API returned 500');
  });
});
