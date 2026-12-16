import { vi } from 'vitest';

let readOnly = false;

/** Refresh the real reactive store without mounting the global app header in unit tests. */
export async function setIssueInstanceReadOnly(value: boolean): Promise<void> {
  readOnly = value;
  vi.doMock('$lib/api/instance-info', () => ({
    fetchInstanceInfo: async () => ({ read_only: readOnly }),
  }));
  const { refreshInstanceInfo } = await import('$lib/instance-info.svelte');
  await refreshInstanceInfo();
}
