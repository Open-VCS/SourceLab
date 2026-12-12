import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';

type TreeResponse = {
  entries: Array<{ path: string; kind: 'file' | 'dir' }>;
  revision: string;
};

type FileResponse = {
  content: string;
  is_binary: boolean;
  path: string;
  revision: string;
};

const fetchTree =
  vi.fn<(repoId: string, path?: string) => Promise<TreeResponse>>();
const findRepositoryFiles = vi.fn();
const fetchFile =
  vi.fn<(repoId: string, path: string) => Promise<FileResponse>>();
const fetchReadme =
  vi.fn<(repoId: string) => Promise<{ content: string; path: string }>>();

const importRepositoryBrowser = async () => {
  vi.doMock('$lib/api/lore', () => ({
    fetchTree,
    fetchFile,
    fetchReadme,
    findRepositoryFiles,
    rawFileUrl: (
      repoId: string,
      path: string,
      revision: string,
      download = false,
    ) =>
      `/api/v1/repos/${repoId}/raw?path=${encodeURIComponent(path)}&revision=${revision}${download ? '&download=1' : ''}`,
  }));
  vi.doMock('$app/navigation', () => ({ goto: vi.fn() }));
  vi.doMock('$app/paths', () => ({ resolve: (path: string) => path }));

  const module = await import(
    '../src/routes/[username]/[reponame]/RepositoryBrowser.svelte'
  );
  return module.default;
};

const tree = (entries: TreeResponse['entries']): TreeResponse => ({
  entries,
  revision: 'revision-1',
});

const file = (content: string, path = 'README.md'): FileResponse => ({
  content,
  is_binary: false,
  path,
  revision: 'revision-1',
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  vi.doUnmock('$lib/api/lore');
  vi.doUnmock('$app/navigation');
  vi.doUnmock('$app/paths');
  window.history.replaceState({}, '', '/');
});

describe('RepositoryBrowser', () => {
  it('loads and renders files and directories', async () => {
    fetchTree.mockResolvedValue(
      tree([
        { path: 'docs', kind: 'dir' },
        { path: 'README.md', kind: 'file' },
      ]),
    );
    const RepositoryBrowser = await importRepositoryBrowser();

    render(RepositoryBrowser, {
      repoId: 'repo-1',
      commitCount: 2,
      commitsHref: '/alice/demo/commits',
      latestCommit: null,
    });

    expect(await screen.findByRole('button', { name: /docs/i })).toBeTruthy();
    expect(screen.getByRole('button', { name: /README\.md/i })).toBeTruthy();
    expect(fetchTree).toHaveBeenCalledWith('repo-1', undefined);
  });

  it('shows the latest commit and links the commit count', async () => {
    fetchTree.mockResolvedValue(tree([{ path: 'README.md', kind: 'file' }]));
    const RepositoryBrowser = await importRepositoryBrowser();

    render(RepositoryBrowser, {
      repoId: 'repo-1',
      commitCount: 9,
      commitsHref: '/alice/demo/commits',
      latestCommit: {
        revision: 'abcdef1234567890',
        summary: 'Latest commit message',
      },
    });

    expect(await screen.findByText('Latest commit message')).toBeTruthy();
    expect(screen.getByText('abcdef12')).toBeTruthy();
    expect(
      screen.getByRole('link', { name: 'abcdef12' }).getAttribute('href'),
    ).toBe('/alice/demo/commits?revision=abcdef1234567890');
    expect(
      screen.getByRole('link', { name: '9 commits' }).getAttribute('href'),
    ).toBe('/alice/demo/commits');
  });

  it('loads and displays a selected file', async () => {
    fetchTree.mockResolvedValue(tree([{ path: 'README.md', kind: 'file' }]));
    fetchFile.mockResolvedValue(file('# VersionLab', 'README.md'));
    const RepositoryBrowser = await importRepositoryBrowser();

    render(RepositoryBrowser, {
      repoId: 'repo-1',
      commitCount: 1,
      commitsHref: '/alice/demo/commits',
      latestCommit: null,
    });
    await fireEvent.click(
      await screen.findByRole('button', { name: /README\.md/i }),
    );

    expect(fetchFile).toHaveBeenCalledWith('repo-1', 'README.md', undefined);
    expect(
      await screen.findByRole('heading', { name: 'VersionLab' }),
    ).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Preview' })).toBeTruthy();
    expect(screen.getByRole('heading', { name: 'README.md' })).toBeTruthy();
  });

  it('previews markdown case-insensitively and keeps source available without rendering raw HTML or unsafe links', async () => {
    fetchTree.mockResolvedValue(tree([{ path: 'GUIDE.MD', kind: 'file' }]));
    fetchFile.mockResolvedValue(
      file(
        '# Guide\n\n[unsafe](javascript:alert(1))\n\n<script>alert(1)</script>',
        'GUIDE.MD',
      ),
    );
    const RepositoryBrowser = await importRepositoryBrowser();
    render(RepositoryBrowser, {
      repoId: 'repo-1',
      commitCount: 1,
      commitsHref: '/alice/demo/commits',
      latestCommit: null,
    });
    await fireEvent.click(
      await screen.findByRole('button', { name: 'GUIDE.MD' }),
    );
    expect(await screen.findByRole('heading', { name: 'Guide' })).toBeTruthy();
    expect(
      screen.getAllByRole('link').some((link) => link.textContent === 'unsafe'),
    ).toBe(false);
    expect(screen.queryByRole('alert')).toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: 'Source' }));
    expect(screen.getByText(/<script>alert\(1\)<\/script>/)).toBeTruthy();
  });

  it('renders an opened markdown file in Preview by default', async () => {
    fetchTree.mockResolvedValue(
      tree([{ path: 'docs/guide.md', kind: 'file' }]),
    );
    fetchFile.mockResolvedValue(file('# Guide preview', 'docs/guide.md'));
    const RepositoryBrowser = await importRepositoryBrowser();
    render(RepositoryBrowser, {
      repoId: 'repo-1',
      commitCount: 1,
      commitsHref: '/alice/demo/commits',
      latestCommit: null,
    });
    await fireEvent.click(
      await screen.findByRole('button', { name: 'guide.md' }),
    );
    expect(
      await screen.findByRole('heading', { name: 'Guide preview' }),
    ).toBeTruthy();
    expect(
      screen
        .getByRole('button', { name: 'Preview' })
        .getAttribute('aria-pressed'),
    ).toBe('true');
  });

  it('renders an error when tree loading fails', async () => {
    fetchTree.mockRejectedValue(new Error('network unavailable'));
    const RepositoryBrowser = await importRepositoryBrowser();

    render(RepositoryBrowser, {
      repoId: 'repo-1',
      commitCount: 0,
      commitsHref: '/alice/demo/commits',
      latestCommit: null,
    });

    expect((await screen.findByRole('alert')).textContent).toContain(
      'Failed to load repository content',
    );
  });

  it('renders the empty directory state', async () => {
    fetchTree.mockResolvedValue(tree([]));
    const RepositoryBrowser = await importRepositoryBrowser();

    render(RepositoryBrowser, {
      repoId: 'repo-1',
      commitCount: 0,
      commitsHref: '/alice/demo/commits',
      latestCommit: null,
    });

    expect(
      await screen.findByText('This managed Lore directory contains no files.'),
    ).toBeTruthy();
  });

  it('navigates directories and updates breadcrumbs', async () => {
    fetchTree
      .mockResolvedValueOnce(tree([{ path: 'src', kind: 'dir' }]))
      .mockResolvedValueOnce(tree([{ path: 'components', kind: 'dir' }]));
    const RepositoryBrowser = await importRepositoryBrowser();

    render(RepositoryBrowser, {
      repoId: 'repo-1',
      commitCount: 3,
      commitsHref: '/alice/demo/commits',
      latestCommit: null,
    });
    await fireEvent.click(await screen.findByRole('button', { name: 'src' }));

    expect(
      await screen.findByRole('button', { name: 'components' }),
    ).toBeTruthy();
    expect(screen.getByRole('link', { name: 'src' })).toBeTruthy();
    expect(screen.getByRole('heading', { name: /src/i })).toBeTruthy();
    expect(fetchTree).toHaveBeenLastCalledWith('repo-1', 'src');
  });

  it('shows the entry name only, not the full repository path', async () => {
    fetchTree
      .mockResolvedValueOnce(tree([{ path: 'docs', kind: 'dir' }]))
      .mockResolvedValueOnce(tree([{ path: 'docs/hello.txt', kind: 'file' }]));
    const RepositoryBrowser = await importRepositoryBrowser();

    render(RepositoryBrowser, {
      repoId: 'repo-1',
      commitCount: 3,
      commitsHref: '/alice/demo/commits',
      latestCommit: null,
    });
    await fireEvent.click(await screen.findByRole('button', { name: 'docs' }));

    expect(
      await screen.findByRole('button', { name: 'hello.txt' }),
    ).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'docs/hello.txt' })).toBeNull();
  });

  it('keeps the selected location in browser history', async () => {
    fetchTree.mockResolvedValue(tree([{ path: 'README.md', kind: 'file' }]));
    fetchFile.mockResolvedValue(file('content'));
    const RepositoryBrowser = await importRepositoryBrowser();

    render(RepositoryBrowser, {
      repoId: 'repo-1',
      commitCount: 1,
      commitsHref: '/alice/demo/commits',
      latestCommit: null,
    });
    await fireEvent.click(
      await screen.findByRole('button', { name: /README\.md/i }),
    );

    await waitFor(() =>
      expect(window.location.search).toBe(
        '?file=README.md&revision=revision-1',
      ),
    );
    expect(window.history.state).toEqual({});
  });

  it('restores a file view from the URL location', async () => {
    window.history.replaceState({}, '', '/?path=docs&file=README.md');
    fetchFile.mockResolvedValue(file('# Restored', 'README.md'));
    const RepositoryBrowser = await importRepositoryBrowser();

    render(RepositoryBrowser, {
      repoId: 'repo-1',
      commitCount: 1,
      commitsHref: '/alice/demo/commits',
      latestCommit: null,
    });

    expect(fetchFile).toHaveBeenCalledWith('repo-1', 'README.md', undefined);
    expect(
      await screen.findByRole('heading', { name: 'Restored' }),
    ).toBeTruthy();
    expect(screen.getByRole('heading', { name: 'docs' })).toBeTruthy();
  });

  it('renders file errors and supports non-Error rejection values', async () => {
    fetchTree.mockResolvedValue(tree([{ path: 'README.md', kind: 'file' }]));
    fetchFile.mockRejectedValue('offline');
    const RepositoryBrowser = await importRepositoryBrowser();
    render(RepositoryBrowser, {
      repoId: 'repo-1',
      commitCount: 1,
      commitsHref: '/alice/demo/commits',
      latestCommit: null,
    });
    await fireEvent.click(
      await screen.findByRole('button', { name: /README\.md/i }),
    );
    expect((await screen.findByRole('alert')).textContent).toContain(
      'Failed to load file',
    );
  });

  it('renders binary file content as unavailable', async () => {
    fetchTree.mockResolvedValue(tree([{ path: 'image.bin', kind: 'file' }]));
    fetchFile.mockResolvedValue({ ...file('', 'image.bin'), is_binary: true });
    const RepositoryBrowser = await importRepositoryBrowser();
    render(RepositoryBrowser, {
      repoId: 'repo-1',
      commitCount: 1,
      commitsHref: '/alice/demo/commits',
      latestCommit: null,
    });
    await fireEvent.click(
      await screen.findByRole('button', { name: /image\.bin/i }),
    );
    expect(
      await screen.findByText(
        'Binary file cannot be displayed in the browser.',
      ),
    ).toBeTruthy();
  });
  it('finds a nested file in the selected revision and opens its real path', async () => {
    fetchTree.mockResolvedValue(tree([{ path: 'docs', kind: 'dir' }]));
    fetchFile.mockResolvedValue(file('# Nested guide', 'docs/setup/guide.md'));
    findRepositoryFiles.mockResolvedValue({
      items: [{ path: 'docs/setup/guide.md', kind: 'file' }],
      truncated: false,
    });
    const RepositoryBrowser = await importRepositoryBrowser();
    const { container } = render(RepositoryBrowser, {
      repoId: 'repo-1',
      repoSlug: 'demo',
      revision: 'revision-1',
      commitsHref: '/alice/demo/commits',
      latestCommit: null,
    });
    const dialog = container.querySelector('dialog');
    if (!dialog) throw new Error('File finder dialog is missing');
    // jsdom does not implement the dialog's modal lifecycle.
    dialog.showModal = () => {
      dialog.open = true;
    };
    dialog.close = () => {
      dialog.open = false;
      dialog.dispatchEvent(new Event('close'));
    };
    await fireEvent.click(
      await screen.findByRole('button', { name: 'Find file' }),
    );
    const query = screen.getByRole('searchbox', {
      name: 'Search file names and paths',
    });
    expect(document.activeElement).toBe(query);
    await fireEvent.input(query, { target: { value: 'guide' } });
    await fireEvent.click(
      await screen.findByRole('link', { name: 'docs/setup/guide.md' }),
    );
    expect(findRepositoryFiles).toHaveBeenCalledWith(
      'repo-1',
      'guide',
      'revision-1',
    );
    expect(fetchFile).toHaveBeenCalledWith(
      'repo-1',
      'docs/setup/guide.md',
      'revision-1',
    );
    expect(
      await screen.findByRole('heading', { name: 'Nested guide' }),
    ).toBeTruthy();
    expect(window.location.search).toContain('path=docs%2Fsetup');
  });
});
