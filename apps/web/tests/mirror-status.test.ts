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

describe('Git LFS origin diagnostics', () => {
  it.each([
    ['lfs_endpoint_origin_required', 'endpoint'],
    ['lfs_download_origin_required', 'download'],
    ['lfs_upload_origin_required', 'upload'],
    ['lfs_verify_origin_required', 'upload verification'],
  ])('identifies the rejected request for %s', (code, phase) => {
    const message = mirrorStatusLabel(code);
    expect(message).toContain(phase);
    expect(message).toContain('HTTPS origin settings');
    expect(message.includes('No Git branch update was attempted.')).toBe(phase.startsWith('upload'));
  });
});
