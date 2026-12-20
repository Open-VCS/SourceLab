import { afterEach, expect, it, vi } from 'vitest';
import { fetchRepositoryPulls } from '../src/lib/api/pull-summary';

afterEach(() => vi.unstubAllGlobals());

function pageWith(href: string) {
  const item = { id: 'opaque', title: 'Public review', state: 'open', source_branch: 'feature', target_branch: 'main', updated_at: '2026-12-01T00:00:00Z', href };
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue(Response.json({ items: [item], page: 1, per_page: 20, total: 1, total_pages: 1 })));
  return fetchRepositoryPulls('repo', { page: 1 });
}

it.each(['/owner/project/pulls/opaque', '/dashboard/pulls/opaque'])('parses safe pull link %s', async (href) => {
  await expect(pageWith(href)).resolves.toMatchObject({ items: [{ href }] });
});

it.each(['https://other.example/l', '//other.example/pulls/id', '/owner/%2e%2e/pulls/opaque', '/owner/project/pulls/%2foutside'])('rejects invalid pull link %s', async (href) => {
  await expect(pageWith(href)).rejects.toThrow();
});
