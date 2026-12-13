import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fetchBranchCatalog } from '$lib/api/branches';
import { fetchFile } from '$lib/api/lore';
import { fetchRepositoryMarkdownTemplate } from '$lib/repositories/markdown-template';

vi.mock('$lib/api/branches', () => ({ fetchBranchCatalog: vi.fn() }));
vi.mock('$lib/api/lore', () => ({ fetchFile: vi.fn() }));

const id = 'local-repo';
const revision = 'a'.repeat(64);
const path = 'ISSUE_TEMPLATE.md';
const body = '## Expected behaviour\n';
const file = { path, revision, content: body, size: body.length, is_binary: false, truncated: false };
const load = (signal = new AbortController().signal) => fetchRepositoryMarkdownTemplate(id, 'issue', signal);

beforeEach(() => {
  vi.resetAllMocks();
  vi.mocked(fetchBranchCatalog).mockResolvedValue({ default_id: 'd', can_publish: false, branches: [
    { id: 'w', name: 'work', revision: 'b'.repeat(64), category: '', current: true },
    { id: 'd', name: 'main', revision, category: '', current: false },
  ] });
  vi.mocked(fetchFile).mockResolvedValue(file);
});

describe('repository Markdown issue template', () => {
  it('loads exact unmodified text at the resolved native default branch', async () => {
    const { signal } = new AbortController();
    await expect(load(signal)).resolves.toBe(body);
    expect(fetchFile).toHaveBeenCalledWith(id, path, revision, signal);
  });
  it.each([
    { path: 'WRONG.md' }, { revision: 'b'.repeat(64) }, { is_binary: true }, { truncated: true },
    { size: 17 * 1024 }, { content: 'é'.repeat(8200), size: undefined }, { content: '\uFFFD', size: 1 }, { content: ' ' }, { content: 'heading\0' },
  ])('ignores unsuitable template contents (%#)', async (override) => {
    vi.mocked(fetchFile).mockResolvedValue({ ...file, ...override });
    await expect(load()).resolves.toBeUndefined();
  });
  it('never falls back to the current branch if the default is not resolvable', async () => {
    vi.mocked(fetchBranchCatalog).mockResolvedValue({ default_id: '', branches: [], can_publish: false });
    await expect(load()).resolves.toBeUndefined();
    expect(fetchFile).not.toHaveBeenCalled();
  });
  it('does not begin another fetch after cancellation', async () => {
    const controller = new AbortController();
    controller.abort();
    await expect(load(controller.signal)).resolves.toBeUndefined();
    expect(fetchFile).not.toHaveBeenCalled();
  });
});
