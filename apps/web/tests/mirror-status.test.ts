import { describe, expect, it } from 'vitest';
import { mirrorStatusLabel } from '$lib/mirror-status';

describe('shared Lore mirror staging diagnostics', () => {
  it.each([
    ['local_publish_candidate_fs_full', 'storage or quota limit'],
    ['local_publish_candidate_fs_denied', 'read-only or SourceLab lacked filesystem permissions'],
    ['local_publish_candidate_fs_failed', 'write the snapshot files'],
    ['local_publish_candidate_lore_stage_failed', 'native Lore could not stage them'],
    ['local_publish_candidate_stage_failed', 'prepare and stage'],
  ])('explains %s and that the branch was not updated', (code, reason) => {
    expect(mirrorStatusLabel(code)).toContain(reason);
    expect(mirrorStatusLabel(code)).toContain('No branch update was attempted.');
  });
});
