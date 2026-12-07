import { recordWorkVisit } from '$lib/api/work';
import { authState } from '$lib/auth.svelte';

/** A history write must not delay a detail page or fail when signed out. */
export function recordViewedWork(
  kind: 'repository' | 'issue' | 'pull',
  id: string,
): void {
  if (!authState.isAuthenticated) return;
  void recordWorkVisit(kind, id).catch(() => {
    // Workspace history is optional when the server is unavailable.
  });
}
