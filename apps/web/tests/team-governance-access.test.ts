import { cleanup, fireEvent, render, waitFor, within } from '@testing-library/svelte';
import { afterEach, expect, it, vi } from 'vitest';
import TeamDeletionPolicy from '../src/lib/dashboard/TeamDeletionPolicy.svelte';
import TeamIssueDefaults from '../src/lib/dashboard/TeamIssueDefaults.svelte';
import TeamIssueIntake from '../src/lib/dashboard/TeamIssueIntake.svelte';
import TeamMirroringPolicy from '../src/lib/dashboard/TeamMirroringPolicy.svelte';
import TeamRepositoryQuota from '../src/lib/dashboard/TeamRepositoryQuota.svelte';
import TeamVisibilityDefaults from '../src/lib/dashboard/TeamVisibilityDefaults.svelte';
import { refreshInstanceInfo } from '../src/lib/instance-info.svelte';

vi.mock('$lib/auth.svelte', () => ({ authState: { isAdmin: false } }));

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it('keeps saved Team policies inspectable but blocks edits and resets until the instance permits writes', async () => {
  let mode: 'unavailable' | 'read-only' | 'writable' = 'unavailable';
  const policies: Record<string, object> = {
    'issue-defaults': { default: 'disabled', instance_enabled: true, effective_enabled: false },
    'visibility-defaults': { default: 'private', require_private: true, instance_visibility: 'private', effective_visibility: 'private' },
    'issue-intake': { policy: 'paused', instance_intake: 'open', effective_intake: 'paused' },
    'deletion-policy': { applicable: true, policy: 'paused', instance_deletion: 'open', effective_deletion: 'paused' },
    'mirroring-policy': { policy: 'inherit', instance_mirroring: 'open', effective_mirroring: 'open' },
    'repository-quota': { applicable: true, local: 3, instance: 20, effective: 3, used: 1 },
  };
  const writes: string[] = [];
  vi.stubGlobal('fetch', async (path: string, init?: RequestInit) => {
    if (path === '/api/v1/instance') {
      if (mode === 'unavailable') return new Response(null, { status: 503 });
      return Response.json({
        name: 'SourceLab', allow_public_registration: false, default_repository_visibility: 'private', read_only: mode === 'read-only',
      });
    }
    const response = policies[path.split('/').pop() ?? ''];
    if (!response) throw new Error('Unexpected request: ' + path);
    if (init?.method === 'PUT') writes.push(path);
    return Response.json(response);
  });
  const props = { teamId: 'test-team' };
  const issues = render(TeamIssueDefaults, { props });
  render(TeamVisibilityDefaults, { props });
  render(TeamIssueIntake, { props });
  render(TeamMirroringPolicy, { props });
  render(TeamDeletionPolicy, { props });
  render(TeamRepositoryQuota, { props });
  const labels = ['Default issue setting', 'Default repository visibility', 'Require private repositories', 'New issue intake policy', 'Managed mirroring policy', 'Managed deletion policy', 'Team repository limit'];
  const controls = await Promise.all(labels.map((label) => issues.findByLabelText(label)));
  controls.push(issues.getByRole('button', { name: 'Use inherited limit' }));
  const assertLocked = () => {
    expect(controls.every((control) => control.matches(':disabled'))).toBe(true);
    expect(issues.getByText('Effective Team limit: 3.')).toBeTruthy();
    expect(issues.getByText('Effective team default: disabled.')).toBeTruthy();
  };
  await refreshInstanceInfo();
  assertLocked();
  mode = 'read-only';
  await fireEvent.click(within(issues.getByRole('region', { name: 'Managed repository quota' })).getByRole('button', { name: 'Retry' }));
  await waitFor(() => expect(issues.getAllByText(/while this instance is read-only/)).toHaveLength(6));
  assertLocked();
  expect(writes).toEqual([]);
  mode = 'writable';
  await refreshInstanceInfo();
  await waitFor(() => expect(controls.every((control) => !control.matches(':disabled'))).toBe(true));
  await fireEvent.click(issues.getByRole('button', { name: 'Use inherited limit' }));
  await fireEvent.click(issues.getByRole('button', { name: 'Save repository quota' }));
  await waitFor(() => expect(writes).toEqual(['/api/v1/teams/test-team/repository-quota']));
});
