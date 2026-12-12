import { afterEach, describe, expect, it, vi } from 'vitest';
import { requestJson, requestResponse } from '../src/lib/api/request';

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
    const fetchMock = vi.fn<typeof fetch>(() =>
      Promise.resolve(new Response(JSON.stringify({}), { status: 200 })),
    );
    vi.stubGlobal('fetch', fetchMock);

    await requestJson('/api/test');

    expect(fetchMock).toHaveBeenCalledWith(
      '/api/test',
      expect.objectContaining({ credentials: 'same-origin' }),
    );
    const init = fetchMock.mock.calls[0]?.[1];
    expect(new Headers(init?.headers).get('content-type')).toBe('application/json');
  });

  it.each([
    ['a Headers instance', () => new Headers({ 'X-Trace': 'abc' })],
    ['a tuple array', () => [['X-Trace', 'abc']] as [string, string][]],
  ])('normalizes %s without dropping custom headers', async (_label, makeHeaders) => {
    const fetchMock = vi.fn<typeof fetch>(() =>
      Promise.resolve(new Response(JSON.stringify({}), { status: 200 })),
    );
    vi.stubGlobal('fetch', fetchMock);

    await requestJson('/api/test', { headers: makeHeaders() });

    const headers = new Headers(fetchMock.mock.calls[0]?.[1]?.headers);
    expect(headers.get('content-type')).toBe('application/json');
    expect(headers.get('x-trace')).toBe('abc');
  });

  it('preserves an explicit caller content type', async () => {
    const fetchMock = vi.fn<typeof fetch>(() =>
      Promise.resolve(new Response(JSON.stringify({}), { status: 200 })),
    );
    vi.stubGlobal('fetch', fetchMock);

    await requestJson('/api/test', {
      method: 'POST',
      headers: { 'content-type': 'application/octet-stream' },
    });

    const headers = new Headers(fetchMock.mock.calls[0]?.[1]?.headers);
    expect(headers.get('content-type')).toBe('application/octet-stream');
  });
});

describe('requestResponse', () => {
  it('omits the JSON content type when requested', async () => {
    const fetchMock = vi.fn<typeof fetch>(() =>
      Promise.resolve(new Response(new Uint8Array([1]), { status: 200 })),
    );
    vi.stubGlobal('fetch', fetchMock);

    await requestResponse('/api/binary', { jsonContentType: false });

    const init = fetchMock.mock.calls[0]?.[1];
    expect(new Headers(init?.headers).has('content-type')).toBe(false);
    expect(init?.credentials).toBe('same-origin');
  });

  it('still sends the JSON content type by default', async () => {
    const fetchMock = vi.fn<typeof fetch>(() =>
      Promise.resolve(new Response(JSON.stringify({}), { status: 200 })),
    );
    vi.stubGlobal('fetch', fetchMock);

    await requestResponse('/api/test');

    const init = fetchMock.mock.calls[0]?.[1];
    expect(new Headers(init?.headers).get('content-type')).toBe('application/json');
  });
});
