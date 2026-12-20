import { afterEach, describe, expect, it, vi } from 'vitest';
import { mergeWorkPull, pullMergeJob } from '../src/lib/api/work';

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

const repositoryId = '00000000-0000-4000-8000-000000000060';
const pullId = '00000000-0000-4000-8000-000000000064';
const source = 'a'.repeat(64);
const target = 'b'.repeat(64);
const revision = 'c'.repeat(64);

describe('pull merge source branch deletion transport', () => {
  it('sends delete_source_branch only when a direct merge requests it', async () => {
    const fetchMock = vi.fn<typeof fetch>()
      .mockResolvedValueOnce(new Response(JSON.stringify({ state: 'merged', revision }), { status: 200 }))
      .mockResolvedValueOnce(new Response(JSON.stringify({ state: 'merged', revision, source_branch_deleted: true }), { status: 200 }));
    vi.stubGlobal('fetch', fetchMock);

    await mergeWorkPull(repositoryId, pullId, source);
    await mergeWorkPull(repositoryId, pullId, source, true);

    const first = fetchMock.mock.calls[0]?.[1];
    const second = fetchMock.mock.calls[1]?.[1];
    expect(first?.method).toBe('POST');
    expect(JSON.parse(String(first?.body))).toEqual({ head_revision: source });
    expect(JSON.parse(String(second?.body))).toEqual({ head_revision: source, delete_source_branch: true });
  });

  it('forwards delete_source_branch for a queued merge and parses its result', async () => {
    const fetchMock = vi.fn<typeof fetch>().mockResolvedValue(
      new Response(JSON.stringify({
        enabled: true,
        job: { id: 'job-1', state: 'merged', revision, can_cancel: false, delete_source_branch: true, source_branch_deleted: true },
      }), { status: 202 }),
    );
    vi.stubGlobal('fetch', fetchMock);

    const result = await pullMergeJob(repositoryId, pullId, {
      method: 'POST', head_revision: source, base_revision: target, wait_for_required_checks: true, delete_source_branch: true,
    }, new AbortController().signal);

    const init = fetchMock.mock.calls[0]?.[1];
    expect(JSON.parse(String(init?.body))).toEqual({
      head_revision: source,
      base_revision: target,
      wait_for_required_checks: true,
      delete_source_branch: true,
    });
    expect(result.job?.delete_source_branch).toBe(true);
    expect(result.job?.source_branch_deleted).toBe(true);
  });
});
