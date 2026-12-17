import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  fetchPullSettings,
  fetchTeamMergeGovernance,
  savePullSettings,
  saveTeamMergeGovernance,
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
  document.cookie = 'sourcelab_csrf=; Max-Age=0';
  vi.unstubAllGlobals();
});

describe('repository pull request settings', () => {
  it('parses and bounds the policy returned by the server', async () => {
    const transport = mockResponse(payload);
    await expect(fetchPullSettings(id)).resolves.toEqual({
      ...payload,
      pull_max_commits: 0,
      required_check_contexts: [],
      require_merge_head_revision: false,
      require_resolved_merge_threads: false,
      retain_merge_source_branch: false,
    });
    expect(transport).toHaveBeenCalledWith(
      '/api/v1/repos/example%20repo/pull-settings',
      expect.objectContaining({ credentials: 'same-origin' }),
    );
    mockResponse({ ...payload, minimum_approvals: 21 });
    await expect(fetchPullSettings(id)).rejects.toThrow();
    const required = {
      ...payload,
      pull_max_commits: 80,
      pull_commit_policy: { instance: 100, team: 50, repository: 80, effective: 50 },
      required_check_contexts: ['ci/build'],
      require_merge_head_revision: false,
      merge_head_revision_policy: { instance: false, team: true, effective: true },
      require_resolved_merge_threads: false,
      merge_discussion_policy: { instance: true, team: false, effective: true },
      retain_merge_source_branch: true,
      merge_source_branch_policy: { instance: false, team: true, effective: true },
      require_code_owner_approval: true,
    };
    mockResponse(required);
    await expect(fetchPullSettings(id)).resolves.toEqual(required);
    mockResponse({ ...required, merge_head_revision_policy: { ...required.merge_head_revision_policy, effective: 'true' } });
    await expect(fetchPullSettings(id)).rejects.toThrow();
    mockResponse({ ...required, merge_discussion_policy: { ...required.merge_discussion_policy, effective: 'true' } });
    await expect(fetchPullSettings(id)).rejects.toThrow();
    mockResponse({ ...required, retain_merge_source_branch: 'true' });
    await expect(fetchPullSettings(id)).rejects.toThrow();
    mockResponse({ ...required, merge_source_branch_policy: { ...required.merge_source_branch_policy, effective: 'true' } });
    await expect(fetchPullSettings(id)).rejects.toThrow();
    mockResponse({ ...required, pull_max_commits: 1001 });
    await expect(fetchPullSettings(id)).rejects.toThrow();
    mockResponse({ ...required, require_code_owner_approval: 'true' });
    await expect(fetchPullSettings(id)).rejects.toThrow();
    mockResponse({ ...payload, required_check_contexts: Array(21).fill('ci/build') });
    await expect(fetchPullSettings(id)).rejects.toThrow();
  });

  it('sends only changed settings with same-origin CSRF protection', async () => {
    const transport = mockResponse(payload);
    document.cookie = 'sourcelab_csrf=test-token';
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

  it('clears only the local source branch rule and keeps inherited retention', async () => {
    const policy = { instance: false, team: true, effective: true };
    const transport = mockResponse({ ...payload, retain_merge_source_branch: false, merge_source_branch_policy: policy });
    document.cookie = 'sourcelab_csrf=test-token';
    await expect(savePullSettings(id, { retain_merge_source_branch: false })).resolves.toMatchObject({
      retain_merge_source_branch: false,
      merge_source_branch_policy: policy,
    });
    expect(transport).toHaveBeenCalledWith(
      '/api/v1/repos/example%20repo/pull-settings',
      expect.objectContaining({
        credentials: 'same-origin',
        headers: expect.objectContaining({ 'X-CSRF-Token': 'test-token' }),
        method: 'PATCH',
        body: '{"retain_merge_source_branch":false}',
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

describe('team merge governance', () => {
  it('parses effective pin and discussion rules and sends only the local resets', async () => {
    const inherited = {
      pull_max_commits: 6,
      instance_pull_max_commits: 10,
      effective_pull_max_commits: 6,
      minimum_approvals: 2,
      instance_minimum_approvals: 0,
      effective_minimum_approvals: 2,
      require_merge_head_revision: false,
      instance_requires_merge_head_revision: true,
      effective_requires_merge_head_revision: true,
      require_resolved_merge_threads: false,
      instance_requires_resolved_merge_threads: true,
      effective_requires_resolved_merge_threads: true,
      required_check_contexts: [],
      instance_required_check_contexts: ['ci/base'],
      effective_required_check_contexts: ['ci/base'],
    };
    mockResponse(inherited);
    await expect(fetchTeamMergeGovernance(id)).resolves.toEqual({ ...inherited, retain_merge_source_branch: false });
    const transport = mockResponse(inherited);
    document.cookie = 'sourcelab_csrf=test-token';
    await expect(saveTeamMergeGovernance(id, { require_merge_head_revision: false, require_resolved_merge_threads: false })).resolves.toEqual({ ...inherited, retain_merge_source_branch: false });
    expect(transport).toHaveBeenCalledWith(
      '/api/v1/teams/example%20repo/merge-governance',
      expect.objectContaining({
        credentials: 'same-origin',
        headers: expect.objectContaining({ 'X-CSRF-Token': 'test-token' }),
        method: 'PUT',
        body: '{"require_merge_head_revision":false,"require_resolved_merge_threads":false}',
      }),
    );
  });

  it('parses effective source branch retention and sends only the Team reset', async () => {
    const policy = {
      minimum_approvals: 0,
      instance_minimum_approvals: 0,
      effective_minimum_approvals: 0,
      retain_merge_source_branch: true,
      instance_retains_merge_source_branch: true,
      effective_retains_merge_source_branch: true,
    };
    mockResponse(policy);
    await expect(fetchTeamMergeGovernance(id)).resolves.toMatchObject(policy);
    mockResponse({ ...policy, effective_retains_merge_source_branch: 'true' });
    await expect(fetchTeamMergeGovernance(id)).rejects.toThrow();

    const reset = { ...policy, retain_merge_source_branch: false };
    const transport = mockResponse(reset);
    document.cookie = 'sourcelab_csrf=test-token';
    await expect(saveTeamMergeGovernance(id, { retain_merge_source_branch: false })).resolves.toMatchObject(reset);
    expect(transport).toHaveBeenCalledWith(
      '/api/v1/teams/example%20repo/merge-governance',
      expect.objectContaining({
        credentials: 'same-origin',
        headers: expect.objectContaining({ 'X-CSRF-Token': 'test-token' }),
        method: 'PUT',
        body: '{"retain_merge_source_branch":false}',
      }),
    );
  });
});
