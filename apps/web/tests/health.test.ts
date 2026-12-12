import { describe, expect, it } from 'vitest';
import { parseHealthResponse, parseReadinessResponse } from '../src/lib/api/health';

describe('parseHealthResponse', () => {
  it('returns a typed healthy response when the backend reports healthy', () => {
    // Given: the backend health contract
    const payload: unknown = { status: 'healthy', version: '0.1.0' };

    // When: the response crosses the API boundary
    const result = parseHealthResponse(payload);

    // Then: the application receives the parsed health model
    expect(result).toEqual({ status: 'healthy', version: '0.1.0' });
  });

  it('rejects an unrecognized health status', () => {
    // Given: a malformed backend payload
    const payload: unknown = { status: 'unknown', service: 'versionlab' };

    // When: the response crosses the API boundary
    const parse = (): unknown => parseHealthResponse(payload);

    // Then: malformed data cannot enter the application
    expect(parse).toThrow();
  });
});

describe('parseReadinessResponse', () => {
  it('returns typed component readiness for a healthy backend', () => {
    // Given: a healthy readiness response with component details
    const payload: unknown = {
      status: 'healthy',
      version: '0.1.0',
      components: [{ name: 'database', status: 'ready', message: 'backend=sqlite' }],
    };

    // When: the response crosses the API boundary
    const result = parseReadinessResponse(payload);

    // Then: overall and component readiness remain available to the view
    expect(result.status).toBe('healthy');
    expect(result.components[0]?.status).toBe('ready');
  });

  it('accepts degraded readiness so the UI can explain partial availability', () => {
    // Given: a degraded readiness response
    const payload: unknown = {
      status: 'degraded',
      version: '0.1.0',
      components: [{ name: 'database', status: 'not_ready' }],
    };

    // When: the response crosses the API boundary
    const result = parseReadinessResponse(payload);

    // Then: degraded status is represented instead of treated as malformed data
    expect(result.status).toBe('degraded');
  });
});

describe('component display contract', () => {
  it('health response has status (not service) as the display field', () => {
    // Given: a real backend health payload
    const payload: unknown = { status: 'healthy', version: '0.1.0' };
    const result = parseHealthResponse(payload);
    // Then: status exists and would display correctly
    expect(result).toHaveProperty('status');
    expect(result).not.toHaveProperty('service');
  });

  it('readiness overall status uses healthy/degraded/unhealthy (not ready/not_ready)', () => {
    // Given: a real backend readiness payload
    const payload: unknown = {
      status: 'healthy',
      version: '0.1.0',
      components: [{ name: 'database', status: 'ready' }],
    };
    const result = parseReadinessResponse(payload);
    // Then: overall status uses health vocabulary
    expect(result.status).toMatch(/^healthy$|^degraded$|^unhealthy$/);
    // And: component status uses readiness vocabulary
    expect(result.components[0]?.status).toMatch(/^ready$|^not_ready$/);
  });
});
