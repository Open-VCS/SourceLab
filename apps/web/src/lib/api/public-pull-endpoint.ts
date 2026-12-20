/** Read-only projection of one pull, scoped to its public repository. */
export const publicPullEndpoint = (repoId: string, pullId: string) =>
  `/api/v1/public/repositories/${encodeURIComponent(repoId)}/pulls/${encodeURIComponent(pullId)}`;
