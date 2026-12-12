import { afterEach, expect, it, vi } from 'vitest';
import { fetchGeometryPreview } from '../src/lib/api/geometry-preview';

afterEach(() => vi.unstubAllGlobals());

const limits = { contentType: 'model/obj', min: 1, max: 4 };


it.each([
  { declared: '3', result: { bytes: new Uint8Array([1, 2, 3]).buffer } },
  { declared: '2', result: { reason: 'limits' } },
  { declared: '4', result: { reason: 'incomplete' } },
])(
  'validates the streamed geometry against length $declared',
  async ({ declared, result }) => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        new Response(new Uint8Array([1, 2, 3]), {
          headers: { 'content-type': 'model/obj', 'content-length': declared },
        }),
      ),
    );
    await expect(
      fetchGeometryPreview(
        'repo',
        { path: 'file.obj', revision: 'rev' },
        limits,
        new AbortController().signal,
      ),
    ).resolves.toEqual(result);
  },
);

it('uses the shared transport without a JSON content type', async () => {
  const fetchMock = vi.fn().mockResolvedValue(
    new Response(new Uint8Array([1, 2, 3]), {
      headers: { 'content-type': 'model/obj', 'content-length': '3' },
    }),
  );
  vi.stubGlobal('fetch', fetchMock);

  await fetchGeometryPreview(
    'repo',
    { path: 'file.obj', revision: 'rev' },
    limits,
    new AbortController().signal,
  );

  expect(fetchMock).toHaveBeenCalledWith(
    '/api/v1/repos/repo/glb-preview?path=file.obj&revision=rev',
    expect.objectContaining({
      credentials: 'same-origin',
      redirect: 'error',
      cache: 'no-store',
    }),
  );
  const init = fetchMock.mock.calls[0]?.[1];
  expect(new Headers(init?.headers).has('content-type')).toBe(false);
});

it('releases the body reader lock after a complete read', async () => {
  const response = new Response(new Uint8Array([1, 2, 3]), {
    headers: { 'content-type': 'model/obj', 'content-length': '3' },
  });
  const stream = response.body;
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue(response));

  await fetchGeometryPreview(
    'repo',
    { path: 'file.obj', revision: 'rev' },
    limits,
    new AbortController().signal,
  );

  expect(stream).not.toBeNull();
  expect(() => stream?.getReader()).not.toThrow();
});

it('releases the body reader lock after rejecting an oversized stream', async () => {
  const response = new Response(new Uint8Array([1, 2, 3]), {
    headers: { 'content-type': 'model/obj', 'content-length': '2' },
  });
  const stream = response.body;
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue(response));

  await expect(
    fetchGeometryPreview(
      'repo',
      { path: 'file.obj', revision: 'rev' },
      limits,
      new AbortController().signal,
    ),
  ).resolves.toEqual({ reason: 'limits' });

  expect(stream).not.toBeNull();
  expect(() => stream?.getReader()).not.toThrow();
});
