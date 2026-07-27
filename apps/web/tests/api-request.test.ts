import { afterEach, describe, expect, it, vi } from 'vitest';
import { requestJson } from '../src/lib/api/request';

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('requestJson', () => {
  it('returns parsed JSON on 200', async () => {
    const data = { id: 1, name: 'test' };
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(JSON.stringify(data), { status: 200 }))),
    );

    await expect(requestJson('/api/test')).resolves.toEqual(data);
  });

  it('throws with server error envelope on 4xx/5xx when { error: "message" } is returned', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'Not found' }), { status: 404 }),
        ),
      ),
    );

    await expect(requestJson('/api/test')).rejects.toThrow('Not found');
  });

  it('throws with status-based fallback when error body is not JSON', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(null, { status: 500 }))),
    );

    await expect(requestJson('/api/test')).rejects.toThrow(
      'Repository API returned 500',
    );
  });

  it('returns undefined on 204 No Content', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(null, { status: 204 }))),
    );

    await expect(requestJson('/api/test')).resolves.toBeUndefined();
  });

  it('with rawResponse: true returns the Response object', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(new Response(JSON.stringify({ ok: true }), { status: 200 })),
      ),
    );

    const result = await requestJson('/api/test', { rawResponse: true });
    expect(result).toBeInstanceOf(Response);
  });

  it('with allowNonOk: true returns JSON even on error status', async () => {
    const data = { detail: 'validation error' };
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(JSON.stringify(data), { status: 422 }))),
    );

    await expect(
      requestJson('/api/test', { allowNonOk: true }),
    ).resolves.toEqual(data);
  });

  it('sends Content-Type: application/json and credentials: same-origin by default', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(new Response(JSON.stringify({}), { status: 200 })),
    );
    vi.stubGlobal('fetch', fetchMock);

    await requestJson('/api/test');

    expect(fetchMock).toHaveBeenCalledWith(
      '/api/test',
      expect.objectContaining({
        credentials: 'same-origin',
        headers: expect.objectContaining({
          'Content-Type': 'application/json',
        }),
      }),
    );
  });
});
