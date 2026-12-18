import { afterEach, describe, expect, it, vi } from 'vitest';
import { fetchHealth, fetchReadiness } from '../src/lib/api/client';

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('fetchHealth', () => {
  it('calls /health and returns a parsed health response', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(JSON.stringify({ status: 'healthy', version: '0.1.0' }), {
          status: 200,
        }),
      ),
    );
    vi.stubGlobal('fetch', fetchMock);

    const result = await fetchHealth();

    expect(result).toEqual({ status: 'healthy', version: '0.1.0' });
    expect(fetchMock).toHaveBeenCalledWith('/health', expect.objectContaining({ credentials: 'same-origin' }));
  });
  it('keeps a descriptive fallback if the health endpoint fails without an error envelope', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(null, { status: 500 })));
    await expect(fetchHealth()).rejects.toThrow('SourceLab API returned 500');
  });

});

describe('fetchReadiness', () => {
  it('calls /ready and returns a parsed readiness response', async () => {
    const payload = {
      status: 'healthy',
      version: '0.1.0',
      components: [{ name: 'database', status: 'ready' }],
    };
    const fetchMock = vi.fn(() =>
      Promise.resolve(new Response(JSON.stringify(payload), { status: 200 })),
    );
    vi.stubGlobal('fetch', fetchMock);

    const result = await fetchReadiness();

    expect(result).toEqual(payload);
    expect(fetchMock).toHaveBeenCalledWith('/ready', expect.objectContaining({ credentials: 'same-origin' }));
  });

  it('parses readiness components when the server returns 503', async () => {
    const payload = {
      status: 'degraded',
      version: '0.1.0',
      components: [{ name: 'database', status: 'not_ready' }],
    };
    const fetchMock = vi.fn(() =>
      Promise.resolve(new Response(JSON.stringify(payload), { status: 503 })),
    );
    vi.stubGlobal('fetch', fetchMock);

    const result = await fetchReadiness();

    expect(result.status).toBe('degraded');
    expect(result.components[0]?.status).toBe('not_ready');
  });

  it.each([
    [502, 'healthy', [{ name: 'database', status: 'ready' }]],
    [503, 'healthy', [{ name: 'database', status: 'ready' }]],
    [200, 'unhealthy', [{ name: 'database', status: 'not_ready' }]],
    [200, 'healthy', [{ name: 'database', status: 'not_ready' }]],
    [200, 'healthy', []],
    [503, 'unhealthy', [{ name: 'database', status: 'ready' }]],
    [200, 'healthy', [{ name: 'other', status: 'ready' }]],
    [200, 'healthy', [{ name: 'database', status: 'ready' }, { name: 'database', status: 'ready' }]],
  ])('rejects inconsistent readiness evidence (%s, %s, %j)', async (http, status, components) => {
    vi.stubGlobal('fetch', vi.fn(async () => Response.json({ status, version: 'test', components }, { status: Number(http) })));
    await expect(fetchReadiness()).rejects.toThrow();
  });
});
