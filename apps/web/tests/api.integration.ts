import { describe, expect, it } from 'vitest';
import { parseHealthResponse, parseReadinessResponse } from '../src/lib/api/health';

const baseUrl = process.env.VERSIONLAB_API_URL ?? 'http://127.0.0.1:18080';

async function getJson(path: string): Promise<unknown> {
  const response = await fetch(`${baseUrl}${path}`);
  expect(response.headers.get('content-type')).toContain('application/json');
  return response.json();
}

describe('VersionLab API contract', () => {
  it('serves the health payload as JSON', async () => {
    parseHealthResponse(await getJson('/health'));
  });

  it('serves the readiness payload as JSON', async () => {
    parseReadinessResponse(await getJson('/ready'));
  });
});
