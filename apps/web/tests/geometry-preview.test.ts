import { afterEach, expect, it, vi } from 'vitest';
import { fetchGeometryPreview } from '../src/lib/api/geometry-preview';

afterEach(() => vi.unstubAllGlobals());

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
        {
          contentType: 'model/obj',
          min: 1,
          max: 4,
        },
        new AbortController().signal,
      ),
    ).resolves.toEqual(result);
  },
);
