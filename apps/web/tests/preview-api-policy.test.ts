import { describe, expect, it } from 'vitest';
import { previewResponse } from './playwright/preview-api';

const origin = 'http://127.0.0.1:4173';
const repo = '00000000-0000-4000-8000-000000000042';
const url = (path: string) => new URL(path, origin);

describe('Playwright preview API fixtures', () => {
  it('only supplies explicitly modeled endpoints, not arbitrary backend responses', () => {
    expect(previewResponse('GET', url('/api/v1/instance/announcements'))).toEqual({ json: [] });
    expect(previewResponse('GET', url(`/api/v1/repos/${repo}/watch`))).toEqual({ json: { watching: false, count: 0 } });
    expect(previewResponse('GET', url(`/api/v1/repos/${repo}/permissions`))).toBeUndefined();
    expect(previewResponse('GET', url('/api/v1/not-yet-mocked'))).toBeUndefined();
    expect(previewResponse('PUT', url(`/api/v1/repos/${repo}/watch`))).toBeUndefined();
  });

  it('models only valid background visit requests without accepting other mutations', () => {
    const endpoint = url('/api/v1/user/work/recent');
    expect(previewResponse('POST', endpoint, () => ({ id: repo, kind: 'repository' }))).toEqual({ status: 204 });
    expect(previewResponse('POST', endpoint, () => ({ id: repo, kind: 'unknown' }))).toBeUndefined();
    expect(previewResponse('DELETE', endpoint)).toBeUndefined();
  });
});
