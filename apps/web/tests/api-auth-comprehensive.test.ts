import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  register,
  login,
  logout,
  fetchCurrentUser,
  createLoreToken,
  listLoreTokens,
  revokeLoreToken,
  loreTokenMetadataSchema,
  managedLoreTokenSchema,
  parseLoreTokenMetadata,
  parseLoreTokenList,
} from '../src/lib/api/auth';

// ---------------------------------------------------------------------------
// Fixtures
// ---------------------------------------------------------------------------

const validUserPayload = {
  id: '550e8400-e29b-41d4-a716-446655440000',
  username: 'alice',
  email: 'alice@example.com',
};

const validAuthResponsePayload = { user: validUserPayload };

const validLoreTokenMetadataPayload = {
  id: '550e8400-e29b-41d4-a716-446655440000',
  name: 'my-token',
  scopes: 'lore:read',
  expires_at: '2026-08-01T00:00:00Z',
  created_at: '2026-07-01T00:00:00Z',
  last_used_at: null,
  revoked_at: null,
};

const validManagedLoreTokenPayload = {
  id: '550e8400-e29b-41d4-a716-446655440000',
  name: 'my-token',
  token: 'sl-token-value',
  scopes: 'lore:read',
  expires_at: '2026-08-01T00:00:00Z',
  remote_url: 'lore://localhost:41337',
};

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

const okResponse = (body: unknown, status = 200): Response =>
  new Response(JSON.stringify(body), { status });

const errorResponse = (error: string, status = 400): Response =>
  new Response(JSON.stringify({ error }), { status });

const noBodyResponse = (status: number): Response => new Response(null, { status });

// ---------------------------------------------------------------------------
// Cleanup
// ---------------------------------------------------------------------------

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

// ---------------------------------------------------------------------------
// register
// ---------------------------------------------------------------------------

describe('register', () => {
  it('returns AuthResponse on success', async () => {
    vi.stubGlobal('fetch', vi.fn(() => Promise.resolve(okResponse(validAuthResponsePayload))));

    const result = await register('alice', 'alice@example.com', 'secret123');
    expect(result.user.username).toBe('alice');
    expect(result.user.email).toBe('alice@example.com');
  });

  it('throws the server error message on failure', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(errorResponse('Username taken', 422))),
    );

    await expect(
      register('alice', 'alice@example.com', 'secret123'),
    ).rejects.toThrow('Username taken');
  });

  it('throws a status-based fallback when error response has no body', async () => {
    vi.stubGlobal('fetch', vi.fn(() => Promise.resolve(noBodyResponse(500))));

    await expect(
      register('alice', 'alice@example.com', 'secret123'),
    ).rejects.toThrow('Auth API returned 500');
  });

  it('POSTs to /api/v1/auth/register with username, email, and password', async () => {
    const fetchMock = vi.fn(() => Promise.resolve(okResponse(validAuthResponsePayload)));
    vi.stubGlobal('fetch', fetchMock);

    await register('alice', 'alice@example.com', 'secret123');

    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/auth/register',
      expect.objectContaining({
        method: 'POST',
        body: JSON.stringify({
          username: 'alice',
          email: 'alice@example.com',
          password: 'secret123',
        }),
        credentials: 'same-origin',
      }),
    );
  });
});

// ---------------------------------------------------------------------------
// login
// ---------------------------------------------------------------------------

describe('login', () => {
  it('returns AuthResponse on success', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(okResponse(validAuthResponsePayload))),
    );

    const result = await login('alice@example.com', 'secret123');
    expect(result.user.username).toBe('alice');
  });

  it('throws the server error message on failure', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(errorResponse('Invalid credentials', 401))),
    );

    await expect(login('alice@example.com', 'wrong')).rejects.toThrow(
      'Invalid credentials',
    );
  });

  it('throws a status-based fallback when error response has no body', async () => {
    vi.stubGlobal('fetch', vi.fn(() => Promise.resolve(noBodyResponse(500))));

    await expect(
      login('alice@example.com', 'secret123'),
    ).rejects.toThrow('Auth API returned 500');
  });

  it('POSTs to /api/v1/auth/login with email and password', async () => {
    const fetchMock = vi.fn(() => Promise.resolve(okResponse(validAuthResponsePayload)));
    vi.stubGlobal('fetch', fetchMock);

    await login('alice@example.com', 'secret123');

    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/auth/login',
      expect.objectContaining({
        method: 'POST',
        body: JSON.stringify({ email: 'alice@example.com', password: 'secret123' }),
        credentials: 'same-origin',
      }),
    );
  });
});

// ---------------------------------------------------------------------------
// logout
// ---------------------------------------------------------------------------

describe('logout', () => {
  it('sends POST /api/v1/auth/logout with CSRF header when cookie exists', async () => {
    vi.spyOn(document, 'cookie', 'get').mockReturnValue(
      'versionlab_csrf=test-csrf-token',
    );
    const fetchMock = vi.fn(() => Promise.resolve(noBodyResponse(204)));
    vi.stubGlobal('fetch', fetchMock);

    await logout();

    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/auth/logout',
      expect.objectContaining({
        method: 'POST',
        body: '{}',
        headers: expect.objectContaining({ 'X-CSRF-Token': 'test-csrf-token' }),
      }),
    );
  });

  it('does not send CSRF header when no cookie exists', async () => {
    const fetchMock = vi.fn(() => Promise.resolve(noBodyResponse(204)));
    vi.stubGlobal('fetch', fetchMock);

    await logout();

    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/auth/logout',
      expect.not.objectContaining({
        headers: expect.objectContaining({ 'X-CSRF-Token': expect.any(String) }),
      }),
    );
  });

  it('resolves on 204 No Content', async () => {
    vi.spyOn(document, 'cookie', 'get').mockReturnValue(
      'versionlab_csrf=test-csrf-token',
    );
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(noBodyResponse(204))),
    );

    await expect(logout()).resolves.toBeUndefined();
  });

  it('throws the server error message on failure', async () => {
    vi.spyOn(document, 'cookie', 'get').mockReturnValue(
      'versionlab_csrf=test-csrf-token',
    );
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(errorResponse('Session expired', 401))),
    );

    await expect(logout()).rejects.toThrow('Session expired');
  });
});

// ---------------------------------------------------------------------------
// fetchCurrentUser
// ---------------------------------------------------------------------------

describe('fetchCurrentUser', () => {
  it('returns UserProfile on success', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(okResponse(validAuthResponsePayload))),
    );

    const result = await fetchCurrentUser();
    expect(result.id).toBe(validUserPayload.id);
    expect(result.username).toBe(validUserPayload.username);
    expect(result.email).toBe(validUserPayload.email);
  });

  it('parses the instance administrator flag', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          okResponse({
            user: { ...validUserPayload, is_admin: true },
          }),
        ),
      ),
    );

    const result = await fetchCurrentUser();
    expect(result.is_admin).toBe(true);
  });

  it('tolerates a missing administrator flag from older deployments', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(okResponse(validAuthResponsePayload))),
    );

    const result = await fetchCurrentUser();
    expect(result.is_admin).toBeUndefined();
  });

  it('throws when server returns an error shape (non-ok with allowNonOk)', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(errorResponse('Unauthorized', 401))),
    );

    await expect(fetchCurrentUser()).rejects.toThrow();
  });

  it('uses credentials same-origin', async () => {
    const fetchMock = vi.fn(() => Promise.resolve(okResponse(validAuthResponsePayload)));
    vi.stubGlobal('fetch', fetchMock);

    await fetchCurrentUser();

    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/auth/me',
      expect.objectContaining({ credentials: 'same-origin' }),
    );
  });
});

// ---------------------------------------------------------------------------
// createLoreToken
// ---------------------------------------------------------------------------

describe('createLoreToken', () => {
  it('returns ManagedLoreToken on success', async () => {
    vi.spyOn(document, 'cookie', 'get').mockReturnValue(
      'versionlab_csrf=test-csrf-token',
    );
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(okResponse(validManagedLoreTokenPayload))),
    );

    const result = await createLoreToken('my-token', 'lore:read', 30);
    expect(result.name).toBe('my-token');
    expect(result.token).toBe('sl-token-value');
    expect(result.scopes).toBe('lore:read');
    expect(result.remote_url).toBe('lore://localhost:41337');
  });

  it('exposes the additive auth_url returned by the server', async () => {
    vi.spyOn(document, 'cookie', 'get').mockReturnValue(
      'versionlab_csrf=test-csrf-token',
    );
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          okResponse({
            ...validManagedLoreTokenPayload,
            auth_url: 'https://auth.example.com',
          }),
        ),
      ),
    );

    const result = await createLoreToken('my-token', 'lore:read', 30);
    expect(result.auth_url).toBe('https://auth.example.com');
  });

  it('sends X-CSRF-Token header when cookie exists', async () => {
    vi.spyOn(document, 'cookie', 'get').mockReturnValue(
      'versionlab_csrf=test-csrf-token',
    );
    const fetchMock = vi.fn(() => Promise.resolve(okResponse(validManagedLoreTokenPayload)));
    vi.stubGlobal('fetch', fetchMock);

    await createLoreToken('my-token', 'lore:read', 30);

    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/auth/lore-tokens',
      expect.objectContaining({
        method: 'POST',
        headers: expect.objectContaining({ 'X-CSRF-Token': 'test-csrf-token' }),
      }),
    );
  });

  it('does not send CSRF header when no cookie exists', async () => {
    const fetchMock = vi.fn(() => Promise.resolve(okResponse(validManagedLoreTokenPayload)));
    vi.stubGlobal('fetch', fetchMock);

    await createLoreToken('my-token', 'lore:read', 30);

    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/auth/lore-tokens',
      expect.not.objectContaining({
        headers: expect.objectContaining({ 'X-CSRF-Token': expect.any(String) }),
      }),
    );
  });

  it('throws the server error message on failure', async () => {
    vi.spyOn(document, 'cookie', 'get').mockReturnValue(
      'versionlab_csrf=test-csrf-token',
    );
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(errorResponse('Invalid scopes', 422))),
    );

    await expect(
      createLoreToken('my-token', 'invalid', 30),
    ).rejects.toThrow('Invalid scopes');
  });

  it('POSTs with name, scopes, and expires_in_days in body', async () => {
    vi.spyOn(document, 'cookie', 'get').mockReturnValue(
      'versionlab_csrf=test-csrf-token',
    );
    const fetchMock = vi.fn(() => Promise.resolve(okResponse(validManagedLoreTokenPayload)));
    vi.stubGlobal('fetch', fetchMock);

    await createLoreToken('my-token', 'lore:write', 90);

    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/auth/lore-tokens',
      expect.objectContaining({
        method: 'POST',
        body: JSON.stringify({
          name: 'my-token',
          scopes: 'lore:write',
          expires_in_days: 90,
        }),
      }),
    );
  });
});

// ---------------------------------------------------------------------------
// listLoreTokens
// ---------------------------------------------------------------------------

describe('listLoreTokens', () => {
  it('returns an array of LoreTokenMetadata on success', async () => {
    const payload = [validLoreTokenMetadataPayload];
    vi.stubGlobal('fetch', vi.fn(() => Promise.resolve(okResponse(payload))));

    const result = await listLoreTokens();
    expect(result).toHaveLength(1);
    const [item] = result;
    if (!item) throw new Error('expected one Lore token');
    expect(item.name).toBe('my-token');
    expect(item.scopes).toBe('lore:read');
  });

  it('returns an empty array when no tokens exist', async () => {
    vi.stubGlobal('fetch', vi.fn(() => Promise.resolve(okResponse([]))));

    const result = await listLoreTokens();
    expect(result).toEqual([]);
  });

  it('throws the server error message on failure', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(errorResponse('Forbidden', 403))),
    );

    await expect(listLoreTokens()).rejects.toThrow('Forbidden');
  });

  it('GETs /api/v1/auth/lore-tokens', async () => {
    const fetchMock = vi.fn(() => Promise.resolve(okResponse([])));
    vi.stubGlobal('fetch', fetchMock);

    await listLoreTokens();

    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/auth/lore-tokens',
      expect.objectContaining({ credentials: 'same-origin' }),
    );
  });
});

// ---------------------------------------------------------------------------
// revokeLoreToken
// ---------------------------------------------------------------------------

describe('revokeLoreToken', () => {
  const tokenId = '550e8400-e29b-41d4-a716-446655440000';

  it('sends DELETE /api/v1/auth/lore-tokens/{id} with CSRF header', async () => {
    vi.spyOn(document, 'cookie', 'get').mockReturnValue(
      'versionlab_csrf=test-csrf-token',
    );
    const fetchMock = vi.fn(() => Promise.resolve(noBodyResponse(204)));
    vi.stubGlobal('fetch', fetchMock);

    await revokeLoreToken(tokenId);

    expect(fetchMock).toHaveBeenCalledWith(
      `/api/v1/auth/lore-tokens/${tokenId}`,
      expect.objectContaining({
        method: 'DELETE',
        headers: expect.objectContaining({ 'X-CSRF-Token': 'test-csrf-token' }),
      }),
    );
  });

  it('does not send CSRF header when no cookie exists', async () => {
    const fetchMock = vi.fn(() => Promise.resolve(noBodyResponse(204)));
    vi.stubGlobal('fetch', fetchMock);

    await revokeLoreToken(tokenId);

    expect(fetchMock).toHaveBeenCalledWith(
      `/api/v1/auth/lore-tokens/${tokenId}`,
      expect.not.objectContaining({
        headers: expect.objectContaining({ 'X-CSRF-Token': expect.any(String) }),
      }),
    );
  });

  it('resolves on 204 No Content', async () => {
    vi.spyOn(document, 'cookie', 'get').mockReturnValue(
      'versionlab_csrf=test-csrf-token',
    );
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(noBodyResponse(204))),
    );

    await expect(revokeLoreToken(tokenId)).resolves.toBeUndefined();
  });

  it('throws the server error message on failure', async () => {
    vi.spyOn(document, 'cookie', 'get').mockReturnValue(
      'versionlab_csrf=test-csrf-token',
    );
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(errorResponse('Token not found', 404))),
    );

    await expect(revokeLoreToken(tokenId)).rejects.toThrow('Token not found');
  });

  it('encodes special characters in the token id', async () => {
    vi.spyOn(document, 'cookie', 'get').mockReturnValue(
      'versionlab_csrf=test-csrf-token',
    );
    const fetchMock = vi.fn(() => Promise.resolve(noBodyResponse(204)));
    vi.stubGlobal('fetch', fetchMock);

    await revokeLoreToken('special/id');

    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/auth/lore-tokens/special%2Fid',
      expect.any(Object),
    );
  });
});

// ---------------------------------------------------------------------------
// loreTokenMetadataSchema
// ---------------------------------------------------------------------------

describe('loreTokenMetadataSchema', () => {
  it('parses a valid payload with all fields', () => {
    const result = loreTokenMetadataSchema.parse(validLoreTokenMetadataPayload);
    expect(result.name).toBe('my-token');
    expect(result.last_used_at).toBeNull();
    expect(result.revoked_at).toBeNull();
  });

  it('accepts payload without optional nullable fields', () => {
    const { last_used_at: _la, revoked_at: _ra, ...payload } =
      validLoreTokenMetadataPayload;
    const result = loreTokenMetadataSchema.parse(payload);
    expect(result.last_used_at).toBeUndefined();
    expect(result.revoked_at).toBeUndefined();
  });

  it('accepts payload with string last_used_at', () => {
    const payload = {
      ...validLoreTokenMetadataPayload,
      last_used_at: '2026-07-15T12:00:00Z',
    };
    const result = loreTokenMetadataSchema.parse(payload);
    expect(result.last_used_at).toBe('2026-07-15T12:00:00Z');
  });

  it('rejects payload with non-uuid id', () => {
    expect(() =>
      loreTokenMetadataSchema.parse({
        ...validLoreTokenMetadataPayload,
        id: 'not-a-uuid',
      }),
    ).toThrow();
  });

  it('rejects payload with empty name', () => {
    expect(() =>
      loreTokenMetadataSchema.parse({
        ...validLoreTokenMetadataPayload,
        name: '',
      }),
    ).toThrow();
  });

  it('rejects payload with empty scopes', () => {
    expect(() =>
      loreTokenMetadataSchema.parse({
        ...validLoreTokenMetadataPayload,
        scopes: '',
      }),
    ).toThrow();
  });

  it('rejects empty payload', () => {
    expect(() => loreTokenMetadataSchema.parse({})).toThrow();
  });
});

// ---------------------------------------------------------------------------
// managedLoreTokenSchema
// ---------------------------------------------------------------------------

describe('managedLoreTokenSchema', () => {
  it('parses a valid payload', () => {
    const result = managedLoreTokenSchema.parse(validManagedLoreTokenPayload);
    expect(result.token).toBe('sl-token-value');
    expect(result.remote_url).toBe('lore://localhost:41337');
    expect(result.auth_url).toBeUndefined();
  });

  it('parses the additive auth_url field when present', () => {
    const result = managedLoreTokenSchema.parse({
      ...validManagedLoreTokenPayload,
      auth_url: 'https://auth.example.com',
    });
    expect(result.auth_url).toBe('https://auth.example.com');
  });

  it('rejects a non-string auth_url', () => {
    expect(() =>
      managedLoreTokenSchema.parse({
        ...validManagedLoreTokenPayload,
        auth_url: 42,
      }),
    ).toThrow();
  });

  it('rejects payload with non-uuid id', () => {
    expect(() =>
      managedLoreTokenSchema.parse({
        ...validManagedLoreTokenPayload,
        id: 'bad',
      }),
    ).toThrow();
  });

  it('rejects payload with empty token', () => {
    expect(() =>
      managedLoreTokenSchema.parse({
        ...validManagedLoreTokenPayload,
        token: '',
      }),
    ).toThrow();
  });

  it('rejects payload with empty remote_url', () => {
    expect(() =>
      managedLoreTokenSchema.parse({
        ...validManagedLoreTokenPayload,
        remote_url: '',
      }),
    ).toThrow();
  });
  it('rejects empty payload', () => {
    expect(() => managedLoreTokenSchema.parse({})).toThrow();
  });
});

// ---------------------------------------------------------------------------
// parseLoreTokenMetadata
// ---------------------------------------------------------------------------

describe('parseLoreTokenMetadata', () => {
  it('returns typed LoreTokenMetadata from valid payload', () => {
    const result = parseLoreTokenMetadata(validLoreTokenMetadataPayload);
    expect(result.id).toBe(validLoreTokenMetadataPayload.id);
    expect(result.name).toBe('my-token');
  });

  it('throws on invalid payload', () => {
    expect(() => parseLoreTokenMetadata({})).toThrow();
  });

  it('throws on null payload', () => {
    expect(() => parseLoreTokenMetadata(null)).toThrow();
  });
});

// ---------------------------------------------------------------------------
// parseLoreTokenList
// ---------------------------------------------------------------------------

describe('parseLoreTokenList', () => {
  it('returns typed array from valid payload', () => {
    const result = parseLoreTokenList([validLoreTokenMetadataPayload]);
    expect(result).toHaveLength(1);
    const [item] = result;
    if (!item) throw new Error('expected one parsed Lore token');
    expect(item.name).toBe('my-token');
  });

  it('returns empty array for empty input', () => {
    const result = parseLoreTokenList([]);
    expect(result).toEqual([]);
  });

  it('throws when payload is not an array', () => {
    expect(() => parseLoreTokenList({})).toThrow();
  });

  it('throws when an element is invalid', () => {
    expect(() => parseLoreTokenList([{ id: 'bad' }])).toThrow();
  });
});
