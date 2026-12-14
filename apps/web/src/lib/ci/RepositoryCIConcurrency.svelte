<script lang="ts">
  import { z } from 'zod';
  import { mutationHeaders } from '$lib/api/csrf';
  import { repositoryEndpoint } from '$lib/api/repository-endpoint';
  import { isRequestAccessDenied, requestErrorWithStatus, requestJson } from '$lib/api/request';
  import './runner-controls.css';

  let { repositoryId }: { repositoryId: string } = $props();
  const response = z.object({ max_active: z.number().int().min(0).max(64) });
  let limit = $state<number | undefined>();
  let loaded = $state(false);
  let loading = $state(true);
  let saving = $state(false);
  let message = $state('');
  let problem = $state('');
  let refreshed = $state(0);
  let lifetime: AbortController | undefined;

  $effect(() => {
    const endpoint = repositoryEndpoint(repositoryId, 'ci-concurrency');
    const current = new AbortController();
    lifetime = current;
    void refreshed;
    loading = true; loaded = false; problem = '';
    void requestJson(endpoint, { signal: current.signal, cache: 'no-store' }).then((data) => {
      if (!current.signal.aborted) {
        limit = response.parse(data).max_active;
        loaded = true;
      }
    }).catch((err: unknown) => {
      if (!current.signal.aborted) problem = err instanceof Error ? err.message : 'Could not load repository CI concurrency.';
    }).finally(() => {
      if (!current.signal.aborted) loading = false;
    });
    return () => current.abort();
  });

  async function save(event: SubmitEvent) {
    event.preventDefault();
    const current = lifetime;
    if (!current || saving || limit === undefined) return;
    message = ''; problem = ''; saving = true;
    try {
      const data = await requestJson(repositoryEndpoint(repositoryId, 'ci-concurrency'), {
        method: 'PUT', headers: mutationHeaders(), signal: current.signal, createError: requestErrorWithStatus,
        body: JSON.stringify({ max_active: limit }),
      });
      if (!current.signal.aborted) {
        limit = response.parse(data).max_active;
        message = 'Repository CI concurrency saved.';
      }
    } catch (err) {
      if (!current.signal.aborted) {
        if (isRequestAccessDenied(err)) { loaded = false; limit = undefined; }
        problem = err instanceof Error ? err.message : 'Could not save repository CI concurrency.';
      }
    } finally {
      if (!current.signal.aborted) saving = false;
    }
  }
</script>

<section class="pool-content" aria-label="Repository CI concurrency">
  <p>Limit how many CI jobs can hold an active lease at once across repository, team and instance runners. Lowering the limit never cancels a job already running.</p>
  {#if problem}<p role="alert">{problem}</p>{/if}
  {#if message}<p role="status">{message}</p>{/if}
  {#if loading}
    <p role="status">Loading repository CI concurrency…</p>
  {:else if !loaded}
    <button type="button" onclick={() => { refreshed++; }}>Retry loading limit</button>
  {:else}
    <form onsubmit={save}>
      <label>Maximum active jobs
        <input type="number" min="0" max="64" step="1" required bind:value={limit} disabled={saving} aria-describedby="repository-ci-limit-help" />
      </label>
      <p class="pool-help" id="repository-ci-limit-help">Use 0 for no additional repository limit. Existing per-runner limits still apply.</p>
      <button type="submit" disabled={saving}>Save concurrency limit</button>
    </form>
  {/if}
</section>
