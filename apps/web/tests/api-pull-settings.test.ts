import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  fetchPullSettings,
  savePullSettings,
} from '../src/lib/api/pull-settings';

const id = 'example repo';
const payload = {
  pulls_enabled: true,
  minimum_approvals: 2,
  invalidate_approvals_on_source_refresh: true,
  merge_message_template: 'Merge %{title}',
};

function mockResponse(data: unknown, status = 200) {
  const fetch = vi
    .fn()
    .mockImplementation(
      async () => new Response(JSON.stringify(data), { status }),
    );
  vi.stubGlobal('fetch', fetch);
  return fetch;
}

afterEach(() => {
  document.cookie = 'versionlab_csrf=; Max-Age=0';
  vi.unstubAllGlobals();
});

describe('repository pull request settings', () => {
  it('parses and bounds the policy returned by the server', async () => {
    const transport = mockResponse(payload);
    await expect(fetchPullSettings(id)).resolves.toEqual({
      ...payload,
      required_check_contexts: [],
    });
    expect(transport).toHaveBeenCalledWith(
      '/api/v1/repos/example%20repo/pull-settings',
      expect.objectContaining({ credentials: 'same-origin' }),
    );
    mockResponse({ ...payload, minimum_approvals: 21 });
    await expect(fetchPullSettings(id)).rejects.toThrow();
    const required = { ...payload, required_check_contexts: ['ci/build'] };
    mockResponse(required);
    await expect(fetchPullSettings(id)).resolves.toEqual(required);
    mockResponse({ ...payload, required_check_contexts: Array(21).fill('ci/build') });
    await expect(fetchPullSettings(id)).rejects.toThrow();
  });

  it('sends only changed settings with same-origin CSRF protection', async () => {
    const transport = mockResponse(payload);
    document.cookie = 'versionlab_csrf=test-token';
    await savePullSettings(id, { minimum_approvals: 2 });
    expect(transport).toHaveBeenCalledWith(
      '/api/v1/repos/example%20repo/pull-settings',
      expect.objectContaining({
        credentials: 'same-origin',
        headers: expect.objectContaining({ 'X-CSRF-Token': 'test-token' }),
        method: 'PATCH',
        body: '{"minimum_approvals":2}',
      }),
    );
  });

  it('keeps the server validation message', async () => {
    mockResponse({ error: 'Unsupported message variable' }, 422);
    await expect(
      savePullSettings(id, { merge_message_template: '%{bad}' }),
    ).rejects.toThrow('Unsupported message variable');
  });
});
