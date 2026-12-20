/**
 * Public Code is a separate shared view of live content. Only the repository
 * response can enable it; an explicit historical pin always keeps its usual
 * access checks. A pin derived from a verified live tree is tracked separately.
 */
type RepositoryScope = { visibility: string; provisioning_state: string; public_code_cache?: boolean } | null;

export function supportsSharedPublicCode(repository: RepositoryScope, revision: string | null | undefined): boolean {
  return repository?.public_code_cache === true && repository.visibility === 'public' &&
    repository.provisioning_state === 'active' && revision == null;
}

export function publicCodeBranch(
  repository: RepositoryScope,
  revision: string | null | undefined,
  branch: string | null | undefined,
): string | undefined {
  if (!supportsSharedPublicCode(repository, revision)) return;
  if (!branch) return 'default';
  return /^[a-f0-9]{32}$/i.test(branch) ? branch.toLowerCase() : undefined;
}

export function addCodeBranch(params: URLSearchParams, codeBranch?: string): void {
  if (codeBranch) params.set('code_branch', codeBranch);
}
