import { afterEach, describe, expect, it, vi } from 'vitest';
import { requestJson, requestOptionalJson } from '../src/lib/api/request';

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('requestJson error boundary', () => {
  it('passes the server error code to a custom error factory', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'Second factor required', code: 'mfa_required' }), {
            status: 401,
          }),
        ),
      ),
    );
    const createError = vi.fn((message: string, code?: string) => new Error(`${message}:${code}`));

    await expect(requestJson('/api/test', { createError })).rejects.toThrow(
      'Second factor required:mfa_required',
    );
    expect(createError).toHaveBeenCalledWith('Second factor required', 'mfa_required', 401);
  });

  it('keeps a valid error message when the optional code is malformed', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'Request rejected', code: 42 }), { status: 400 }),
        ),
      ),
    );
    const createError = vi.fn((message: string, code?: string) => new Error(`${message}:${code}`));

    await expect(requestJson('/api/test', { createError })).rejects.toThrow('Request rejected:undefined');
    expect(createError).toHaveBeenCalledWith('Request rejected', undefined, 400);
  });

  it('uses a status-derived fallback when the envelope is malformed', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('not-json', { status: 502 }))),
    );

    await expect(
      requestJson('/api/test', { fallbackMessage: (status) => `Upload failed (${status}).` }),
    ).rejects.toThrow('Upload failed (502).');
  });

  it('omits the JSON content type for FormData bodies', async () => {
    const fetchMock = vi.fn<typeof fetch>().mockResolvedValue(
      new Response(JSON.stringify({ ok: true }), { status: 201 }),
    );
    vi.stubGlobal('fetch', fetchMock);

    const body = new FormData();
    body.set('name', 'artifact');
    await requestJson('/api/test', { method: 'POST', body });

    const init = fetchMock.mock.calls[0]?.[1];
    expect(new Headers(init?.headers).has('content-type')).toBe(false);
    expect(init?.credentials).toBe('same-origin');
  });
});

describe('requestOptionalJson', () => {
  it('treats 404 as an absent optional resource', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(null, { status: 404 }))),
    );

    await expect(requestOptionalJson('/api/test', 'Missing')).resolves.toBeUndefined();
  });

  it('treats 204 as an absent optional resource without parsing a body', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(null, { status: 204 }))),
    );

    await expect(requestOptionalJson('/api/test', 'Missing')).resolves.toBeUndefined();
  });

  it('surfaces the server error envelope instead of the fallback', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'Profile is private', code: 42 }), { status: 403 }),
        ),
      ),
    );

    await expect(requestOptionalJson('/api/test', 'Missing')).rejects.toThrow('Profile is private');
  });
});
