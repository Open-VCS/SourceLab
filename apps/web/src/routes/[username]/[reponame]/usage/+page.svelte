<script lang="ts">
  import { page } from '$app/state';
  import { fetchRepositoryUsage, type RepositoryUsage } from '$lib/api/repository-usage';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import { useRepositoryWorkspace } from '$lib/repositories/workspace.svelte';

  initialiseAuth();
  const workspace = useRepositoryWorkspace();

  const owner = $derived(page.params.username ?? '');
  const slug = $derived(page.params.reponame ?? '');
  const repoHref = $derived(`/${encodeURIComponent(owner)}/${encodeURIComponent(slug)}`);

  let repositoryId = $state('');
  let scan = $state(0);
  let usage = $state<RepositoryUsage | null>(null);
  let accessError = $state('');
  let scanError = $state('');
  let checkingAccess = $state(true);
  let calculating = $state(false);
  let view = $state<'location' | 'types'>('location');
  let pageError = $state('');
  let paging = $state(false);
  let pagingRequest: AbortController | undefined;

  $effect(() => {
    const status = authState.status;
    const username = owner;
    const repository = slug;
    repositoryId = '';
    accessError = '';
    usage = null;
    view = 'location';
    checkingAccess = true;
    if (status === 'loading' || !username || !repository) return;
    if (!authState.isAuthenticated) {
      accessError = 'Sign in as a repository administrator to view usage.';
      checkingAccess = false;
      return;
    }
    let current = true;
    void workspace.repository(username, repository).then(async (repo) => {
      if (!current) return;
      const permissions = await workspace.permissions(repo.id);
      if (!current) return;
      if (!permissions.can_admin) {
        accessError = 'Only repository administrators can view usage.';
      } else {
        repositoryId = repo.id;
      }
    }).catch((cause: unknown) => {
      if (current) accessError = cause instanceof Error ? cause.message : 'Unable to open this repository.';
    }).finally(() => {
      if (current) checkingAccess = false;
    });
    return () => { current = false; };
  });

  $effect(() => {
    // Re-run this read on every Recalculate request, not only on navigation.
    const request = scan;
    const id = repositoryId;
    scanError = '';
    calculating = false;
    pageError = '';
    paging = false;
    if (!id) return;
    const controller = new AbortController();
    calculating = true;
    void fetchRepositoryUsage(id, controller.signal).then((result) => {
      if (!controller.signal.aborted && request === scan) usage = result;
    }).catch((cause: unknown) => {
      if (!controller.signal.aborted) {
        scanError = cause instanceof Error ? cause.message : 'Unable to measure repository usage.';
      }
    }).finally(() => {
      if (!controller.signal.aborted) calculating = false;
    });
    return () => {
      controller.abort();
      pagingRequest?.abort();
    };
  });

  async function changeTypePage(next: number) {
    const current = usage;
    const measurement = current?.file_types?.measurement_id;
    if (!current || !repositoryId || !measurement || paging || calculating) return;
    const controller = new AbortController();
    pagingRequest = controller;
    paging = true;
    pageError = '';
    try {
      const result = await fetchRepositoryUsage(repositoryId, controller.signal, { measurement, page: next });
      if (controller.signal.aborted) return;
      if (result.file_types?.measurement_id !== measurement || result.revision !== current.revision || result.file_types.page !== next) {
        throw new Error('The file-type page did not match this measurement. Recalculate usage to try again.');
      }
      usage = result;
    } catch (cause) {
      if (!controller.signal.aborted) pageError = cause instanceof Error ? cause.message : 'Unable to load more file types.';
    } finally {
      if (!controller.signal.aborted) paging = false;
      if (pagingRequest === controller) pagingRequest = undefined;
    }
  }

  const number = new Intl.NumberFormat(undefined, { maximumFractionDigits: 2 });
  const files = (count: number) => `${number.format(count)} ${count === 1 ? 'file' : 'files'}`;
  const shares = new Intl.NumberFormat(undefined, { maximumFractionDigits: 1, style: 'percent' });
  const date = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'medium' });
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB'];
  function formatBytes(bytes: number): string {
    const unit = bytes === 0 ? 0 : Math.min(units.length - 1, Math.floor(Math.log2(bytes) / 10));
    return `${number.format(bytes / (1024 ** unit))} ${units[unit]}`;
  }
  const groupName = (group: RepositoryUsage['groups'][number]) =>
    group.kind === 'root' ? 'Root files' : group.kind === 'other' ? 'Other folders and files' : `${group.name}/`;
  const share = (bytes: number, total: number) => total === 0 ? 0 : bytes / total;
  const formatShare = (bytes: number, total: number) => {
    const value = share(bytes, total);
    return value > 0 && value < 0.001 ? '<0.1%' : shares.format(value);
  };
</script>

<svelte:head><title>Usage · {owner}/{slug} · SourceLab</title></svelte:head>

<div class="usage">
  <header class="usage-heading">
    <div>
      <h1>Usage</h1>
      <p>See how much data is tracked on the default Lore branch.</p>
    </div>
    {#if repositoryId}
      <button class="control" type="button" onclick={() => { scan += 1; }} disabled={calculating}>
        {calculating ? 'Calculating…' : 'Recalculate usage'}
      </button>
    {/if}
  </header>

  {#if checkingAccess || (calculating && !usage)}
    <p class="notice" role="status">Measuring repository usage…</p>
  {:else if accessError}
    <p class="notice" role="alert">{accessError}</p>
  {/if}
  {#if scanError}
    <p class="notice" role="alert">
      {scanError}{usage ? ' Showing the last successful measurement.' : ''}
    </p>
  {/if}
  {#if usage}
    <section class="breakdown" aria-labelledby="usage-breakdown" aria-busy={calculating}>
      <header>
        <h2 id="usage-breakdown">Usage breakdown</h2>
        <p>File sizes at <strong>{usage.branch}</strong>: <a
          href={`${repoHref}?revision=${encodeURIComponent(usage.revision)}`}
          title={usage.revision}
        ><code>{usage.revision.slice(0, 12)}</code></a></p>
      </header>
      <div class="summary">
        <div><strong title={`${number.format(usage.bytes)} bytes`}>{formatBytes(usage.bytes)}</strong> total tracked size</div>
        <span>{files(usage.files)}</span>
      </div>
      <nav class="views" aria-label="Breakdown views">
        <button class="control" type="button" aria-pressed={view === 'location'} onclick={() => { view = 'location'; }}>Locations</button>
        <button class="control" type="button" aria-pressed={view === 'types'} onclick={() => { view = 'types'; }}>File types</button>
      </nav>
      {#if usage.files === 0}
        <p class="notice">This revision has no regular tracked files.</p>
      {:else if view === 'location'}
        {#if usage.bytes > 0}
          <div class="chart" aria-hidden="true">
            {#each usage.groups as group, index (`${group.kind}:${group.name}`)}
              <span data-color={index} style:flex-grow={share(group.bytes, usage.bytes)}></span>
            {/each}
          </div>
        {/if}
        <table>
          <thead>
            <tr><th scope="col">Location</th><th scope="col">Files</th><th scope="col">Size</th><th scope="col">Share</th></tr>
          </thead>
          <tbody>
            {#each usage.groups as group, index (`${group.kind}:${group.name}`)}
              <tr>
                <th scope="row"><span class="swatch" data-color={index} aria-hidden="true"></span>{groupName(group)}</th>
                <td>{number.format(group.files)}</td>
                <td title={`${number.format(group.bytes)} bytes`}>{formatBytes(group.bytes)}</td>
                <td>{formatShare(group.bytes, usage.bytes)}</td>
              </tr>
            {/each}
          </tbody>
        </table>
      {:else if usage.file_types}
        <div aria-busy={paging}>
          <p class="types-description">Grouped by the last filename extension, regardless of letter case. Shares refer to this entire revision.</p>
          {#if pageError}<p class="notice" role="alert">{pageError}</p>{/if}
          <table aria-label="Tracked usage by file type">
            <thead>
              <tr><th scope="col">Extension</th><th scope="col">Files</th><th scope="col">Size</th><th scope="col">Share</th></tr>
            </thead>
            <tbody>
              {#each usage.file_types.groups as group (group.extension)}
                <tr>
                  <th scope="row">{#if group.extension}<code>{group.extension}</code>{:else}No extension{/if}</th>
                  <td>{number.format(group.files)}</td>
                  <td title={`${number.format(group.bytes)} bytes`}>{formatBytes(group.bytes)}</td>
                  <td>{formatShare(group.bytes, usage.bytes)}</td>
                </tr>
              {/each}
            </tbody>
          </table>
          {#if usage.file_types.pages > 1}
            {@const current = usage.file_types.page}
            <nav class="pagination" aria-label="File types pagination">
              <button class="control" type="button" disabled={paging || calculating || current <= 1}
                onclick={() => void changeTypePage(current - 1)}>Previous</button>
              <span role="status">Page {current} of {usage.file_types.pages} · {number.format(usage.file_types.total)} file types</span>
              <button class="control" type="button" disabled={paging || calculating || current >= usage.file_types.pages}
                onclick={() => void changeTypePage(current + 1)}>Next</button>
            </nav>
          {/if}
        </div>
      {:else}
        <p class="notice">File type data is not available in this report. Recalculate usage or check your SourceLab version.</p>
      {/if}
      <footer>
        <p>Last measured <time datetime={usage.measured_at}>{date.format(new Date(usage.measured_at))}</time>.</p>
        {#if usage.excluded_entries > 0}
          <p>{number.format(usage.excluded_entries)} linked {usage.excluded_entries === 1 ? 'entry was' : 'entries were'} excluded from the total.</p>
        {/if}
        <p>Sizes are before compression or deduplication. They exclude links, other branches and history, and do not represent disk usage or a storage quota.</p>
      </footer>
    </section>
  {/if}
</div>

<style>
  .usage { padding-block: var(--space-4); }
  .usage-heading { display: flex; align-items: flex-start; justify-content: space-between; flex-wrap: wrap; gap: var(--space-3); margin-bottom: var(--space-5); }
  .control { background: var(--color-surface-3); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); cursor: pointer; padding: var(--space-2) var(--space-3); min-height: 40px; font: 600 var(--type-body) var(--font-ui); }
  .control:hover:enabled, .control[aria-pressed="true"] { background: var(--color-surface-selected); border-color: var(--color-signal-1); }
  .control:disabled { color: var(--color-ink-2); opacity: 0.65; cursor: not-allowed; }
  .views, .pagination { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); margin-block: var(--space-3); }
  .pagination span, .types-description { color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
  .types-description { margin-bottom: var(--space-2); }
  h1, h2, p { margin: 0; }
  h1 { font: 650 var(--type-title) var(--font-ui); }
  h2 { font: 650 var(--type-subheading) var(--font-ui); }
  p { margin-top: var(--space-1); color: var(--color-ink-2); font: var(--type-body) var(--font-ui); overflow-wrap: anywhere; }
  .notice { padding: var(--space-3); background: var(--color-surface-2); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); margin-bottom: var(--space-3); }
  .breakdown { background: var(--color-surface-2); border: 1px solid var(--color-line-2); border-radius: var(--radius-panel); padding: clamp(var(--space-2), 2vw, var(--space-5)); min-width: 0; }
  .summary { display: flex; align-items: baseline; justify-content: space-between; flex-wrap: wrap; gap: var(--space-1) var(--space-3); margin: var(--space-5) 0 var(--space-2); color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .summary strong { font: 650 var(--type-heading) var(--font-ui); color: var(--color-ink-1); }
  .chart { display: flex; background: var(--color-surface-3); border-radius: var(--radius-pill); height: var(--space-3); overflow: hidden; margin: var(--space-3) 0; }
  .chart span { flex-basis: 0; }
  .swatch { display: inline-block; vertical-align: baseline; width: var(--space-2); height: var(--space-2); margin-inline-end: var(--space-2); border-radius: var(--radius-pill); }
  [data-color='0'] { background: var(--color-signal-1); }
  [data-color='1'] { background: var(--color-status-info); }
  [data-color='2'] { background: var(--color-status-attention); }
  [data-color='3'] { background: var(--color-status-error); }
  [data-color='4'] { background: color-mix(in srgb, var(--color-status-info) 60%, var(--color-status-error)); }
  [data-color='5'] { background: var(--color-ink-3); }
  table { width: 100%; border-collapse: collapse; font: var(--type-body) var(--font-ui); font-variant-numeric: tabular-nums; }
  th, td { border-bottom: 1px solid var(--color-line-1); padding: var(--space-2); }
  thead th { color: var(--color-ink-2); font-weight: 600; vertical-align: bottom; }
  tbody th { font-weight: 500; }
  th:first-child { text-align: start; overflow-wrap: anywhere; }
  th:not(:first-child), td { text-align: end; }
  td { color: var(--color-ink-2); }
  footer { margin-top: var(--space-3); }
  footer p { font: var(--type-caption) var(--font-ui); }
  @media (max-width: 480px) { th, td { padding-inline: var(--space-1); } }
</style>
