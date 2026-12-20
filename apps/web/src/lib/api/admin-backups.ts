import { z } from 'zod';

import { readJsonWithDeadline } from './read-deadline';

const backupStatusSchema = z.object({
  enabled: z.boolean(),
  scope: z.enum(['database', 'full']),
  mode: z.enum(['full', 'incremental']),
  runner: z.enum(['online', 'offline_host']),
  result: z.enum(['never', 'running', 'failed', 'verified']),
  message: z.string().nullish(),
  last_attempt_at: z.string().nullish(),
  last_success_at: z.string().nullish(),
  archive: z.string().nullish(),
  archive_presence: z.enum(['matches_record', 'missing', 'changed', 'unavailable', 'not_checked']).optional(),
  attempt_activity: z.enum(['lock_held', 'no_runner', 'unknown']).optional(),
  next_run_at: z.string().nullish(),
});

export type BackupStatus = z.infer<typeof backupStatusSchema>;

export async function fetchAdminBackupStatus(signal?: AbortSignal, scope: 'database' | 'optional' = 'optional'): Promise<BackupStatus> {
  const path = scope === 'database' ? '/api/v1/admin/backups/database' : '/api/v1/admin/backups';
  return backupStatusSchema.parse(await readJsonWithDeadline(
    path,
    { signal, errorLabel: 'Backup status' },
    'The backup status request timed out. Refresh to try again.',
  ));
}
