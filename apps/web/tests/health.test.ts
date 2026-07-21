import { describe, expect, it } from 'vitest';
import { parseHealthResponse } from '../src/lib/api/health';

describe('parseHealthResponse', () => {
  it('returns a typed healthy response when the backend reports healthy', () => {
    // Given: the backend health contract
    const payload: unknown = { status: 'ok', service: 'sourcelab' };

    // When: the response crosses the API boundary
    const result = parseHealthResponse(payload);

    // Then: the application receives the parsed health model
    expect(result).toEqual({ status: 'ok', service: 'sourcelab' });
  });

  it('rejects an unrecognized health status', () => {
    // Given: a malformed backend payload
    const payload: unknown = { status: 'unknown', service: 'sourcelab' };

    // When: the response crosses the API boundary
    const parse = (): unknown => parseHealthResponse(payload);

    // Then: malformed data cannot enter the application
    expect(parse).toThrow();
  });
});
