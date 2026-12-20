import { afterEach, describe, expect, it, vi } from 'vitest';

import {
  fetchInstanceConfiguration,
  instanceConfigurationSchema,
  updateInstanceConfiguration,
} from '../src/lib/api/instance-configuration';

const sampleSetting = {
  key: 'instance.name',
  section: 'instance',
  label: 'Instance name',
  description: 'Name shown in the instance header.',
  type: 'string',
  value: 'SourceLab',
  default: 'SourceLab',
  source: 'toml',
  editable: true,
  sensitive: false,
  restart_required: false,
  restart_pending: false,
};

const fixture = { revision: 'abc', settings: [sampleSetting] };

afterEach(() => {
  vi.unstubAllGlobals();
  document.cookie = 'sourcelab_csrf=; Max-Age=0';
});

describe('instance configuration API', () => {
  it('requests uncached same-origin configuration with credentials', async () => {
    const fetch = vi.fn().mockResolvedValue(Response.json(fixture));
    vi.stubGlobal('fetch', fetch);
    expect(await fetchInstanceConfiguration()).toEqual(fixture);
    expect(fetch).toHaveBeenCalledWith(
      '/api/v1/admin/configuration',
      expect.objectContaining({
        credentials: 'same-origin',
        cache: 'no-store',
      }),
    );
  });

  it('sends the revision and typed changes under CSRF protection', async () => {
    document.cookie = 'sourcelab_csrf=test-csrf';
    const fetch = vi.fn().mockResolvedValue(Response.json(fixture));
    vi.stubGlobal('fetch', fetch);
    await updateInstanceConfiguration('abc', {
      'instance.name': 'New name',
      'authentication.allow_public_registration': false,
    });
    expect(fetch).toHaveBeenCalledWith(
      '/api/v1/admin/configuration',
      expect.objectContaining({
        method: 'PATCH',
        credentials: 'same-origin',
        headers: expect.objectContaining({ 'X-CSRF-Token': 'test-csrf' }),
        body: '{"revision":"abc","changes":{"instance.name":"New name","authentication.allow_public_registration":false}}',
      }),
    );
  });

  it('rejects any response exposing or allowing edits of a sensitive value', () => {
    for (const fields of [
      { value: 'not-redacted' },
      { default: 'not-redacted' },
      { running_value: 'not-redacted' },
      { editable: true },
    ]) {
      expect(
        instanceConfigurationSchema.safeParse({
          revision: 'abc',
          settings: [
            {
              ...sampleSetting,
              sensitive: true,
              editable: false,
              default: undefined,
              value: undefined,
              ...fields,
            },
          ],
        }).success,
      ).toBe(false);
    }
  });
});
