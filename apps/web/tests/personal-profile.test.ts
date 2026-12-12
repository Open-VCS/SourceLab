import { afterEach, describe, expect, it, vi } from 'vitest';
import { fetchPersonalProfile } from '../src/lib/api/personal-profile';

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('fetchPersonalProfile', () => {
  it('returns null when the optional profile is absent', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(null, { status: 404 }))),
    );

    await expect(fetchPersonalProfile()).resolves.toBeNull();
  });

  it('returns null for a no-content response', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(null, { status: 204 }))),
    );

    await expect(fetchPersonalProfile()).resolves.toBeNull();
  });

  it('surfaces the server error envelope', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'Profile is private' }), { status: 403 }),
        ),
      ),
    );

    await expect(fetchPersonalProfile('alice')).rejects.toThrow('Profile is private');
  });
});
