import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  approveDevice,
  denyDevice,
  deviceAuthorizationSchema,
  fetchDeviceAuthorization,
} from '../src/lib/api/lore';

const authorizationPayload = {
  user_code: 'ABCD-EFGH',
  client_id: 'versionlab',
  scopes: ['lore:read', 'lore:write'],
  status: 'pending',
  expires_at: '2026-12-06T13:00:00Z',
};

const jsonResponse = (body: unknown, status = 200): Response =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });

const clearCsrfCookie = (): void => {
  document.cookie = 'versionlab_csrf=; expires=Thu, 01 Jan 1970 00:00:00 GMT; path=/';
};

beforeEach(() => {
  clearCsrfCookie();
});

afterEach(() => {
  vi.unstubAllGlobals();
  clearCsrfCookie();
});

describe('deviceAuthorizationSchema', () => {
  it('parses a device authorization', () => {
    expect(deviceAuthorizationSchema.parse(authorizationPayload)).toEqual(
      authorizationPayload,
    );
  });

  it('rejects unknown scopes and statuses', () => {
    expect(() =>
      deviceAuthorizationSchema.parse({ ...authorizationPayload, scopes: ['lore:admin'] }),
    ).toThrow();
    expect(() =>
      deviceAuthorizationSchema.parse({ ...authorizationPayload, status: 'waiting' }),
    ).toThrow();
  });

  it('rejects a missing user code', () => {
    const missing: Record<string, unknown> = { ...authorizationPayload };
    delete missing.user_code;
    expect(() => deviceAuthorizationSchema.parse(missing)).toThrow();
  });
});

describe('fetchDeviceAuthorization', () => {
  it('requests the signed-in user code and returns a typed result', async () => {
    const fetchMock = vi.fn(() => Promise.resolve(jsonResponse(authorizationPayload)));
    vi.stubGlobal('fetch', fetchMock);

    const result = await fetchDeviceAuthorization('ABCD-EFGH');

    expect(result.user_code).toBe('ABCD-EFGH');
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/auth/device?user_code=ABCD-EFGH',
      expect.objectContaining({ credentials: 'same-origin' }),
    );
  });

  it('surfaces the server error for an unknown code', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(jsonResponse({ error: 'device code not found' }, 404))),
    );

    await expect(fetchDeviceAuthorization('NOPE-NOPE')).rejects.toThrow('device code not found');
  });

  it('surfaces the server error for an expired code', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(jsonResponse({ error: 'device code has expired' }, 410))),
    );

    await expect(fetchDeviceAuthorization('ABCD-EFGH')).rejects.toThrow('device code has expired');
  });

  it('surfaces unauthenticated access', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(jsonResponse({ error: 'authentication required' }, 401))),
    );

    await expect(fetchDeviceAuthorization('ABCD-EFGH')).rejects.toThrow('authentication required');
  });
});

describe('approveDevice', () => {
  it('posts the user code with the CSRF token', async () => {
    document.cookie = 'versionlab_csrf=csrf-value; path=/';
    const fetchMock = vi.fn(() =>
      Promise.resolve(jsonResponse({ user_code: 'ABCD-EFGH', status: 'approved' })),
    );
    vi.stubGlobal('fetch', fetchMock);

    const result = await approveDevice('ABCD-EFGH');

    expect(result).toEqual({ user_code: 'ABCD-EFGH', status: 'approved' });
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/auth/device/approve',
      expect.objectContaining({
        method: 'POST',
        credentials: 'same-origin',
        body: JSON.stringify({ user_code: 'ABCD-EFGH' }),
        headers: expect.objectContaining({ 'X-CSRF-Token': 'csrf-value' }),
      }),
    );
  });

  it('omits the CSRF header when the cookie is absent', async () => {
    const fetchMock = vi.fn<(input: string, init?: RequestInit) => Promise<Response>>(() =>
      Promise.resolve(jsonResponse({ user_code: 'ABCD-EFGH', status: 'approved' })),
    );
    vi.stubGlobal('fetch', fetchMock);

    await approveDevice('ABCD-EFGH');

    const init = fetchMock.mock.calls[0]?.[1] as RequestInit | undefined;
    expect(init?.headers).not.toHaveProperty('X-CSRF-Token');
  });

  it('surfaces a CSRF rejection', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          jsonResponse({ error: 'permission denied: CSRF token validation failed' }, 403),
        ),
      ),
    );

    await expect(approveDevice('ABCD-EFGH')).rejects.toThrow(
      'permission denied: CSRF token validation failed',
    );
  });

  it('surfaces a decided code conflict', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(jsonResponse({ error: 'device code was already decided' }, 409)),
      ),
    );

    await expect(approveDevice('ABCD-EFGH')).rejects.toThrow('device code was already decided');
  });

  it('surfaces an expired code', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(jsonResponse({ error: 'device code has expired' }, 410))),
    );

    await expect(approveDevice('ABCD-EFGH')).rejects.toThrow('device code has expired');
  });
});

describe('denyDevice', () => {
  it('posts the denial with the CSRF token', async () => {
    document.cookie = 'versionlab_csrf=csrf-value; path=/';
    const fetchMock = vi.fn(() =>
      Promise.resolve(jsonResponse({ user_code: 'ABCD-EFGH', status: 'denied' })),
    );
    vi.stubGlobal('fetch', fetchMock);

    const result = await denyDevice('ABCD-EFGH');

    expect(result).toEqual({ user_code: 'ABCD-EFGH', status: 'denied' });
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/auth/device/deny',
      expect.objectContaining({
        method: 'POST',
        body: JSON.stringify({ user_code: 'ABCD-EFGH' }),
        headers: expect.objectContaining({ 'X-CSRF-Token': 'csrf-value' }),
      }),
    );
  });

  it('surfaces unauthenticated access', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(jsonResponse({ error: 'authentication required' }, 401))),
    );

    await expect(denyDevice('ABCD-EFGH')).rejects.toThrow('authentication required');
  });

  it('rejects a malformed success payload', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(jsonResponse({ user_code: 'ABCD-EFGH' }))),
    );

    await expect(denyDevice('ABCD-EFGH')).rejects.toThrow();
  });
});
