import { afterEach, describe, expect, it, vi } from 'vitest';
import { fetchManualPipelineHistory, fetchPipelineJobDetails, fetchProjectRunners, queueManualPipeline, registerProjectRunner } from '../src/lib/api/ci-pool';
import { fetchPipelineSchedule, savePipelineSchedule, setPipelineSchedulePaused } from '../src/lib/api/ci-schedule';

const id = '00000000-0000-4000-8000-000000000051';
const rowId = '00000000-0000-4000-8000-000000000052';
const worker = { id: rowId, repository_id: id, native_repository_id: 'a'.repeat(32), name: 'Studio build host', expires_at: 1800000000 };
const run = { id: rowId, repository_id: id, branch_id: 'b'.repeat(32), revision: 'c'.repeat(64), attempts: 0, state: 'queued', created_at: 1799990000, finished_at: 0 };
const token = 'sl_pool_runner_example';

function mocked(payload: unknown, status = 200) {
  const send = vi.fn(async () => new Response(JSON.stringify(payload), { status }));
  vi.stubGlobal('fetch', send);
  return send;
}

afterEach(() => {
  vi.unstubAllGlobals();
  document.cookie = 'sourcelab_csrf=; Max-Age=0';
});

describe('repository CI pool API', () => {
  it('keeps scheduled caches explicit, validates protected parallel mode and rejects a silently downgraded save', async () => {
    const schedule = { branch_id: run.branch_id, interval_minutes: 15, parallel: true, next_at: 1800000000, last_at: 0 };
    const cached = { ...schedule, cache: true, last_result: 'cache_variables', instance_paused: true };
    const signal = new AbortController().signal;
    mocked(schedule);
    await expect(fetchPipelineSchedule(id, signal)).resolves.toEqual({ ...schedule, instance_paused: false });
    document.cookie = 'sourcelab_csrf=pool-test';
    const send = mocked(cached);
    await expect(savePipelineSchedule(id, run.branch_id, 15, { parallel: true, cache: true }, signal)).resolves.toEqual(cached);
    expect(send).toHaveBeenCalledWith(`/api/v1/repos/${id}/ci-pipeline-schedule`, expect.objectContaining({
      method: 'PUT', headers: expect.objectContaining({ 'X-CSRF-Token': 'pool-test' }),
      body: JSON.stringify({ branch_id: run.branch_id, interval_minutes: 15, parallel: true, cache: true }),
    }));
    mocked({ ...cached, instance_paused: 'true' });
    await expect(fetchPipelineSchedule(id, signal)).rejects.toThrow();
    mocked({ ...cached, parallel: false });
    await expect(fetchPipelineSchedule(id, signal)).rejects.toThrow();
    mocked(schedule);
    await expect(savePipelineSchedule(id, run.branch_id, 15, { parallel: true, cache: true }, signal)).rejects.toThrow('did not match');
  });

  it('pauses or resumes only the saved schedule and keeps instance policy separate', async () => {
    const schedule = { branch_id: run.branch_id, interval_minutes: 30, next_at: 1800000000, last_at: 0 };
    const signal = new AbortController().signal;
    document.cookie = 'sourcelab_csrf=pool-test';
    const send = mocked({ ...schedule, paused: true });
    await expect(setPipelineSchedulePaused(id, true, signal)).resolves.toEqual({ ...schedule, paused: true, instance_paused: false });
    expect(send).toHaveBeenCalledWith(`/api/v1/repos/${id}/ci-pipeline-schedule`, expect.objectContaining({
      method: 'PATCH', cache: 'no-store', credentials: 'same-origin', signal,
      headers: expect.objectContaining({ 'X-CSRF-Token': 'pool-test' }),
      body: JSON.stringify({ paused: true }),
    }));
    const resumed = { ...schedule, paused: false, instance_paused: true };
    mocked(resumed);
    await expect(setPipelineSchedulePaused(id, false, signal)).resolves.toEqual(resumed);
    mocked({ ...schedule, instance_paused: true });
    await expect(setPipelineSchedulePaused(id, false, signal)).rejects.toThrow('did not match');
    mocked({ ...schedule, paused: false });
    await expect(setPipelineSchedulePaused(id, true, signal)).rejects.toThrow('did not match');
  });

  it('retains only the cache opt-in for each job and rejects malformed flags', async () => {
    const plain = { name: 'Verify', stage: 0, state: 'queued', attempts: 0 };
    const cached = { ...plain, name: 'Build', cache_enabled: true };
    mocked({ id: rowId, jobs: [{ ...cached, cache_key: 'local-only', cache_key_digest: 'a'.repeat(64) }, plain] });
    await expect(fetchPipelineJobDetails(id, rowId)).resolves.toEqual({ id: rowId, jobs: [cached, plain] });
    mocked({ id: rowId, jobs: [{ ...cached, cache_enabled: 'false' }] });
    await expect(fetchPipelineJobDetails(id, rowId)).rejects.toThrow();
  });

  it('keeps credentials out of list results and requires the scoped token on registration', async () => {
    mocked([{ ...worker, token }]);
    await expect(fetchProjectRunners(id)).resolves.toEqual([worker]);
    mocked({ ...worker, token });
    await expect(registerProjectRunner({ repositoryId: id, name: worker.name, days: 90 })).resolves.toEqual({ ...worker, token });
    mocked({ ...worker, token: 'sl_status_wrong' });
    await expect(registerProjectRunner({ repositoryId: id, name: worker.name, days: 90 })).rejects.toThrow();
  });

  it('fails closed on another repository or unsupported state', async () => {
    mocked({ items: [{ ...run, repository_id: rowId }] });
    await expect(fetchManualPipelineHistory(id, '')).rejects.toThrow('did not match this repository');
    mocked({ items: [{ ...run, state: 'unknown' }] });
    await expect(fetchManualPipelineHistory(id, '')).rejects.toThrow();
  });

  it('accepts an opaque continuation and scopes every paged result', async () => {
    const send = mocked({ items: [run], next_before: 'next-page' });
    await expect(fetchManualPipelineHistory(id, 'cursor')).resolves.toEqual({ items: [run], next_before: 'next-page' });
    expect(send).toHaveBeenCalledWith(`/api/v1/repos/${id}/ci-pipeline-history?before=cursor`, expect.objectContaining({ cache: 'no-store' }));
    mocked({ items: Array.from({ length: 31 }, () => run) });
    await expect(fetchManualPipelineHistory(id, '')).rejects.toThrow();
  });

  it('sends only an exact source pin and rejects shifted or zero revisions', async () => {
    const send = mocked(run, 201);
    document.cookie = 'sourcelab_csrf=pool-test';
    await expect(queueManualPipeline({ repositoryId: id, branchId: run.branch_id, pin: run.revision })).resolves.toEqual(run);
    expect(send).toHaveBeenCalledWith(`/api/v1/repos/${id}/ci-pipelines`, expect.objectContaining({
      method: 'POST', cache: 'no-store', credentials: 'same-origin', headers: expect.objectContaining({ 'X-CSRF-Token': 'pool-test' }),
      body: JSON.stringify({ branch_id: run.branch_id, revision: run.revision }),
    }));
    await expect(queueManualPipeline({ repositoryId: id, branchId: run.branch_id, pin: '0'.repeat(64) })).rejects.toThrow('Choose an exact Lore branch');
    expect(send).toHaveBeenCalledTimes(1);
    mocked({ ...run, revision: 'd'.repeat(64) }, 201);
    await expect(queueManualPipeline({ repositoryId: id, branchId: run.branch_id, pin: run.revision })).rejects.toThrow('did not match the selected revision');
  });
});
