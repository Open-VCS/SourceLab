import type { RepositorySettings, RepositorySettingsUpdate } from '$lib/api/settings';

export type RepositorySettingsSession = {
  readonly settings: RepositorySettings;
  readonly repositoryId: string;
  readonly repositoryPath: string;
  applyIconVersion(version?: string): void;
  refresh(): Promise<void>;
  update(changes: RepositorySettingsUpdate): Promise<RepositorySettings>;
};

export function createSettingsSave(run: () => Promise<void>) {
  let submitting = $state(false);
  let message = $state('');
  let failed = $state(false);

  return {
    get submitting() { return submitting; },
    get message() { return message; },
    get failed() { return failed; },
    async submit() {
      if (submitting) return;
      submitting = true;
      message = '';
      failed = false;
      try {
        await run();
        message = 'Changes saved.';
      } catch (cause: unknown) {
        failed = true;
        message = cause instanceof Error ? cause.message : 'Failed to save settings';
      } finally {
        submitting = false;
      }
    },
  };
}
