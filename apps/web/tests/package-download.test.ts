import { describe, expect, it } from 'vitest';
import { repositoryPackageDownloadHref } from '../src/lib/api/packages';

const repoId = '00000000-0000-4000-8000-000000000042';
const packageId = '00000000-0000-4000-8000-000000000055';

describe('package download route', () => {
  it('uses the exact same-origin package endpoint and both validated IDs', () => {
    expect(repositoryPackageDownloadHref(repoId, packageId)).toBe(
      `/api/v1/repos/${repoId}/package-download?id=${packageId}`,
    );
  });

  it('refuses IDs that could change the origin, path, or query', () => {
    for (const invalid of ['//example.test', '../unrelated', `${packageId}&other=1`]) {
      expect(() => repositoryPackageDownloadHref(invalid, packageId)).toThrow();
      expect(() => repositoryPackageDownloadHref(repoId, invalid)).toThrow();
    }
  });
});
