import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  fetchHealth,
  fetchReadiness,
  requestJson,
} from '../src/lib/api/client';

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('requestJson', () => {
  it('returns parsed JSON from a successful response', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(JSON.stringify({ status: 'healthy', version: '0.1.0' }), {
          status: 200,
        }),
      ),
    );
    vi.stubGlobal('fetch', fetchMock);

    const result = await requestJson('/health');

    expect(result).toEqual({ status: 'healthy', version: '0.1.0' });
    expect(fetchMock).toHaveBeenCalledWith('/health');
  });

  it('throws on an error status when allowUnhealthyResponse is false', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(new Response(null, { status: 500 })),
    );
    vi.stubGlobal('fetch', fetchMock);

    await expect(requestJson('/health')).rejects.toThrow(
      'SourceLab API returned 500',
    );
  });

  it('returns parsed JSON on an error status when allowUnhealthyResponse is true', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({
            status: 'degraded',
            version: '0.1.0',
            components: [],
          }),
          { status: 503 },
        ),
      ),
    );
    vi.stubGlobal('fetch', fetchMock);

    const result = await requestJson('/ready', true);

    expect(result).toEqual({
      status: 'degraded',
      version: '0.1.0',
      components: [],
    });
  });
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
    expect(fetchMock).toHaveBeenCalledWith('/health');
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
    expect(fetchMock).toHaveBeenCalledWith('/ready');
  });

  it('calls /ready with allowUnhealthyResponse so an unhealthy status still returns data', async () => {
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
});
