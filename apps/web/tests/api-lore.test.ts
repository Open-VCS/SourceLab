import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  treeEntrySchema,
  treeResponseSchema,
  fileResponseSchema,
  historyEntrySchema,
  historyResponseSchema,
  readmeResponseSchema,
  commitRequestSchema,
  commitResponseSchema,
  fetchTree,
  fetchFile,
  fetchHistory,
  fetchReadme,
  commitFiles,
} from '../src/lib/api/lore';

const repoId = 'test-repo-id';

describe('treeEntrySchema', () => {
  it('parses a valid file entry', () => {
    const payload: unknown = { path: 'src/main.rs', kind: 'file' };
    const result = treeEntrySchema.parse(payload);
    expect(result.path).toBe('src/main.rs');
    expect(result.kind).toBe('file');
  });

  it('parses a valid dir entry', () => {
    const payload: unknown = { path: 'src/', kind: 'dir' };
    const result = treeEntrySchema.parse(payload);
    expect(result.path).toBe('src/');
    expect(result.kind).toBe('dir');
  });

  it('rejects payload with missing path', () => {
    const payload: unknown = { kind: 'file' };
    expect(() => treeEntrySchema.parse(payload)).toThrow();
  });

  it('rejects payload with missing kind', () => {
    const payload: unknown = { path: 'src/main.rs' };
    expect(() => treeEntrySchema.parse(payload)).toThrow();
  });

  it('rejects payload with invalid kind', () => {
    const payload: unknown = { path: 'src/main.rs', kind: 'symlink' };
    expect(() => treeEntrySchema.parse(payload)).toThrow();
  });

  it('parses payload with empty path', () => {
    const payload: unknown = { path: '', kind: 'file' };
    const result = treeEntrySchema.parse(payload);
    expect(result.path).toBe('');
  });
});

describe('treeResponseSchema', () => {
  it('parses a valid tree response', () => {
    const payload: unknown = {
      entries: [
        { path: 'src/', kind: 'dir' },
        { path: 'README.md', kind: 'file' },
      ],
      revision: 'abc123',
    };
    const result = treeResponseSchema.parse(payload);
    expect(result.entries).toHaveLength(2);
    expect(result.revision).toBe('abc123');
  });

  it('parses tree with empty entries', () => {
    const payload: unknown = { entries: [], revision: 'abc123' };
    const result = treeResponseSchema.parse(payload);
    expect(result.entries).toEqual([]);
  });

  it('rejects payload with missing revision', () => {
    const payload: unknown = {
      entries: [{ path: 'README.md', kind: 'file' }],
    };
    expect(() => treeResponseSchema.parse(payload)).toThrow();
  });
});

describe('fileResponseSchema', () => {
  it('parses a valid file response', () => {
    const payload: unknown = {
      content: 'fn main() {}',
      is_binary: false,
      path: 'src/main.rs',
      revision: 'def456',
    };
    const result = fileResponseSchema.parse(payload);
    expect(result.content).toBe('fn main() {}');
    expect(result.is_binary).toBe(false);
    expect(result.path).toBe('src/main.rs');
    expect(result.revision).toBe('def456');
  });

  it('parses a binary file response', () => {
    const payload: unknown = {
      content: '',
      is_binary: true,
      path: 'logo.png',
      revision: 'ghi789',
    };
    const result = fileResponseSchema.parse(payload);
    expect(result.is_binary).toBe(true);
    expect(result.content).toBe('');
  });

  it('rejects payload with missing is_binary', () => {
    const payload: unknown = {
      content: 'fn main() {}',
      path: 'src/main.rs',
      revision: 'def456',
    };
    expect(() => fileResponseSchema.parse(payload)).toThrow();
  });

  it('rejects payload with missing content', () => {
    const payload: unknown = {
      is_binary: false,
      path: 'src/main.rs',
      revision: 'def456',
    };
    expect(() => fileResponseSchema.parse(payload)).toThrow();
  });
});

describe('historyEntrySchema', () => {
  it('parses a valid history entry', () => {
    const payload: unknown = { revision: 'abc123', summary: 'Fix bug' };
    const result = historyEntrySchema.parse(payload);
    expect(result.revision).toBe('abc123');
    expect(result.summary).toBe('Fix bug');
  });

  it('rejects payload with missing summary', () => {
    const payload: unknown = { revision: 'abc123' };
    expect(() => historyEntrySchema.parse(payload)).toThrow();
  });
});

describe('historyResponseSchema', () => {
  it('parses response with has_more true', () => {
    const payload: unknown = {
      entries: [
        { revision: 'abc', summary: 'First' },
        { revision: 'def', summary: 'Second' },
      ],
      has_more: true,
      total: 42,
    };
    const result = historyResponseSchema.parse(payload);
    expect(result.entries).toHaveLength(2);
    expect(result.has_more).toBe(true);
    expect(result.total).toBe(42);
  });

  it('parses response with has_more false', () => {
    const payload: unknown = {
      entries: [{ revision: 'abc', summary: 'Only' }],
      has_more: false,
      total: 1,
    };
    const result = historyResponseSchema.parse(payload);
    expect(result.has_more).toBe(false);
  });

  it('rejects payload missing has_more', () => {
    const payload: unknown = {
      entries: [{ revision: 'abc', summary: 'Only' }],
      total: 1,
    };
    expect(() => historyResponseSchema.parse(payload)).toThrow();
  });

  it('rejects payload missing total', () => {
    const payload: unknown = {
      entries: [{ revision: 'abc', summary: 'Only' }],
      has_more: false,
    };
    expect(() => historyResponseSchema.parse(payload)).toThrow();
  });
});

describe('readmeResponseSchema', () => {
  it('parses a valid readme response', () => {
    const payload: unknown = {
      content: '# Project',
      path: 'README.md',
    };
    const result = readmeResponseSchema.parse(payload);
    expect(result.content).toBe('# Project');
    expect(result.path).toBe('README.md');
  });

  it('rejects payload with missing path', () => {
    const payload: unknown = { content: '# Project' };
    expect(() => readmeResponseSchema.parse(payload)).toThrow();
  });
});

describe('commitRequestSchema', () => {
  it('parses a valid commit request', () => {
    const payload: unknown = {
      message: 'Initial commit',
      files: ['src/main.rs', 'README.md'],
    };
    const result = commitRequestSchema.parse(payload);
    expect(result.message).toBe('Initial commit');
    expect(result.files).toEqual(['src/main.rs', 'README.md']);
  });

  it('rejects payload with empty message', () => {
    const payload: unknown = { message: '', files: [] };
    expect(() => commitRequestSchema.parse(payload)).toThrow();
  });

  it('rejects payload with missing files', () => {
    const payload: unknown = { message: 'Initial commit' };
    expect(() => commitRequestSchema.parse(payload)).toThrow();
  });
});

describe('commitResponseSchema', () => {
  it('parses a valid commit response', () => {
    const payload: unknown = {
      revision: 'abc123',
      message: 'Initial commit',
    };
    const result = commitResponseSchema.parse(payload);
    expect(result.revision).toBe('abc123');
    expect(result.message).toBe('Initial commit');
  });

  it('rejects payload with missing revision', () => {
    const payload: unknown = { message: 'Initial commit' };
    expect(() => commitResponseSchema.parse(payload)).toThrow();
  });
});

describe('fetchTree', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('fetches tree listing and returns parsed response', async () => {
    const responseData = {
      entries: [{ path: 'README.md', kind: 'file' }],
      revision: 'abc',
    };
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(new Response(JSON.stringify(responseData), { status: 200 })),
      ),
    );

    const result = await fetchTree(repoId);
    expect(result.entries).toHaveLength(1);
    expect(result.revision).toBe('abc');
  });

  it('calls /api/v1/repos/{id}/tree without query params', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(JSON.stringify({ entries: [], revision: 'r1' }), { status: 200 }),
      ),
    );
    vi.stubGlobal('fetch', fetchMock);

    await fetchTree(repoId);
    expect(fetchMock).toHaveBeenCalledWith(
      `/api/v1/repos/${repoId}/tree`,
      expect.objectContaining({ credentials: 'same-origin' }),
    );
  });

  it('appends path query parameter', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(JSON.stringify({ entries: [], revision: 'r1' }), { status: 200 }),
      ),
    );
    vi.stubGlobal('fetch', fetchMock);

    await fetchTree(repoId, 'src/');
    expect(fetchMock).toHaveBeenCalledWith(
      `/api/v1/repos/${repoId}/tree?path=src%2F`,
      expect.anything(),
    );
  });

  it('appends path and revision query parameters', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(JSON.stringify({ entries: [], revision: 'r1' }), { status: 200 }),
      ),
    );
    vi.stubGlobal('fetch', fetchMock);

    await fetchTree(repoId, 'src/', 'v2');
    expect(fetchMock).toHaveBeenCalledWith(
      `/api/v1/repos/${repoId}/tree?path=src%2F&revision=v2`,
      expect.anything(),
    );
  });

  it('throws with server error message on non-ok response', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'Not found' }), { status: 404 }),
        ),
      ),
    );

    await expect(fetchTree(repoId)).rejects.toThrow('Not found');
  });

  it('throws with status fallback when error body is missing', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(null, { status: 500 }))),
    );

    await expect(fetchTree(repoId)).rejects.toThrow('Repository API returned 500');
  });

  it('throws when server returns 204', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(null, { status: 204 }))),
    );

    await expect(fetchTree(repoId)).rejects.toThrow();
  });

  it('rejects on network failure', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.reject(new Error('Network error'))),
    );

    await expect(fetchTree(repoId)).rejects.toThrow('Network error');
  });
});

describe('fetchFile', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('fetches file content and returns parsed response', async () => {
    const responseData = {
      content: 'fn main() {}',
      is_binary: false,
      path: 'src/main.rs',
      revision: 'abc',
    };
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(new Response(JSON.stringify(responseData), { status: 200 })),
      ),
    );

    const result = await fetchFile(repoId, 'src/main.rs');
    expect(result.content).toBe('fn main() {}');
    expect(result.path).toBe('src/main.rs');
  });

  it('calls /api/v1/repos/{id}/file with path param', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({ content: '', is_binary: false, path: 'f', revision: 'r1' }),
          { status: 200 },
        ),
      ),
    );
    vi.stubGlobal('fetch', fetchMock);

    await fetchFile(repoId, 'src/main.rs');
    expect(fetchMock).toHaveBeenCalledWith(
      `/api/v1/repos/${repoId}/file?path=src%2Fmain.rs`,
      expect.objectContaining({ credentials: 'same-origin' }),
    );
  });

  it('appends revision query parameter', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({ content: '', is_binary: false, path: 'f', revision: 'r2' }),
          { status: 200 },
        ),
      ),
    );
    vi.stubGlobal('fetch', fetchMock);

    await fetchFile(repoId, 'src/main.rs', 'v3');
    expect(fetchMock).toHaveBeenCalledWith(
      `/api/v1/repos/${repoId}/file?path=src%2Fmain.rs&revision=v3`,
      expect.anything(),
    );
  });

  it('throws with server error message on non-ok response', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'File not found' }), { status: 404 }),
        ),
      ),
    );

    await expect(fetchFile(repoId, 'missing.rs')).rejects.toThrow('File not found');
  });

  it('throws with status fallback when error body is missing', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(null, { status: 500 }))),
    );

    await expect(fetchFile(repoId, 'f.rs')).rejects.toThrow('Repository API returned 500');
  });

  it('throws when server returns 204', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(null, { status: 204 }))),
    );

    await expect(fetchFile(repoId, 'f.rs')).rejects.toThrow();
  });

  it('rejects on network failure', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.reject(new Error('Network error'))),
    );

    await expect(fetchFile(repoId, 'f.rs')).rejects.toThrow('Network error');
  });
});

describe('fetchHistory', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('fetches history and returns parsed response', async () => {
    const responseData = {
      entries: [
        { revision: 'abc', summary: 'First commit' },
        { revision: 'def', summary: 'Second commit' },
      ],
      has_more: false,
      total: 2,
    };
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(new Response(JSON.stringify(responseData), { status: 200 })),
      ),
    );

    const result = await fetchHistory(repoId);
    expect(result.entries).toHaveLength(2);
    expect(result.has_more).toBe(false);
  });

  it('calls /api/v1/repos/{id}/history without params', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({ entries: [], has_more: false, total: 0 }),
          { status: 200 },
        ),
      ),
    );
    vi.stubGlobal('fetch', fetchMock);

    await fetchHistory(repoId);
    expect(fetchMock).toHaveBeenCalledWith(
      `/api/v1/repos/${repoId}/history`,
      expect.objectContaining({ credentials: 'same-origin' }),
    );
  });

  it('appends limit query parameter', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({ entries: [], has_more: false, total: 0 }),
          { status: 200 },
        ),
      ),
    );
    vi.stubGlobal('fetch', fetchMock);

    await fetchHistory(repoId, 10);
    expect(fetchMock).toHaveBeenCalledWith(
      `/api/v1/repos/${repoId}/history?limit=10`,
      expect.anything(),
    );
  });

  it('throws with server error message on non-ok response', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'Forbidden' }), { status: 403 }),
        ),
      ),
    );

    await expect(fetchHistory(repoId)).rejects.toThrow('Forbidden');
  });

  it('throws with status fallback when error body is missing', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(null, { status: 500 }))),
    );

    await expect(fetchHistory(repoId)).rejects.toThrow('Repository API returned 500');
  });

  it('throws when server returns 204', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(null, { status: 204 }))),
    );

    await expect(fetchHistory(repoId)).rejects.toThrow();
  });

  it('rejects on network failure', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.reject(new Error('Network error'))),
    );

    await expect(fetchHistory(repoId)).rejects.toThrow('Network error');
  });
});

describe('fetchReadme', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('fetches readme and returns parsed response', async () => {
    const responseData = {
      content: '# Project Title',
      path: 'README.md',
    };
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(new Response(JSON.stringify(responseData), { status: 200 })),
      ),
    );

    const result = await fetchReadme(repoId);
    expect(result.content).toBe('# Project Title');
    expect(result.path).toBe('README.md');
  });

  it('calls /api/v1/repos/{id}/readme', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({ content: '# Title', path: 'README.md' }),
          { status: 200 },
        ),
      ),
    );
    vi.stubGlobal('fetch', fetchMock);

    await fetchReadme(repoId);
    expect(fetchMock).toHaveBeenCalledWith(
      `/api/v1/repos/${repoId}/readme`,
      expect.objectContaining({ credentials: 'same-origin' }),
    );
  });

  it('throws with server error message on non-ok response', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'Repository not found' }), { status: 404 }),
        ),
      ),
    );

    await expect(fetchReadme(repoId)).rejects.toThrow('Repository not found');
  });

  it('throws with status fallback when error body is missing', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(null, { status: 500 }))),
    );

    await expect(fetchReadme(repoId)).rejects.toThrow('Repository API returned 500');
  });

  it('throws when server returns 204', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(null, { status: 204 }))),
    );

    await expect(fetchReadme(repoId)).rejects.toThrow();
  });

  it('rejects on network failure', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.reject(new Error('Network error'))),
    );

    await expect(fetchReadme(repoId)).rejects.toThrow('Network error');
  });
});

describe('commitFiles', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('commits files and returns parsed response', async () => {
    const responseData = {
      revision: 'abc123',
      message: 'Add new feature',
    };
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(new Response(JSON.stringify(responseData), { status: 200 })),
      ),
    );

    const result = await commitFiles(repoId, {
      message: 'Add new feature',
      files: ['src/main.rs'],
    });
    expect(result.revision).toBe('abc123');
    expect(result.message).toBe('Add new feature');
  });

  it('calls /api/v1/repos/{id}/commit with POST and JSON body', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({ revision: 'r1', message: 'msg' }),
          { status: 200 },
        ),
      ),
    );
    vi.stubGlobal('fetch', fetchMock);

    await commitFiles(repoId, {
      message: 'Initial commit',
      files: ['README.md', 'src/lib.rs'],
    });

    expect(fetchMock).toHaveBeenCalledWith(
      `/api/v1/repos/${repoId}/commit`,
      expect.objectContaining({
        method: 'POST',
        credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ message: 'Initial commit', files: ['README.md', 'src/lib.rs'] }),
      }),
    );
  });

  it('throws with server error message on non-ok response', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'Commit rejected' }), { status: 422 }),
        ),
      ),
    );

    await expect(
      commitFiles(repoId, { message: 'bad', files: [] }),
    ).rejects.toThrow('Commit rejected');
  });

  it('throws with status fallback when error body is missing', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(null, { status: 500 }))),
    );

    await expect(
      commitFiles(repoId, { message: 'msg', files: [] }),
    ).rejects.toThrow('Repository API returned 500');
  });

  it('throws when server returns 204', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(null, { status: 204 }))),
    );

    await expect(
      commitFiles(repoId, { message: 'msg', files: [] }),
    ).rejects.toThrow();
  });

  it('rejects on network failure', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.reject(new Error('Network error'))),
    );

    await expect(
      commitFiles(repoId, { message: 'msg', files: [] }),
    ).rejects.toThrow('Network error');
  });
});
