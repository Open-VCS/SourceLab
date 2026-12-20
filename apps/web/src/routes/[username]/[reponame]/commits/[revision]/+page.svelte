<script lang="ts">
import { page } from '$app/state';
import { type CommitChanges, fetchCommitChanges } from '$lib/api/commit-changes';
import { authState, initialiseAuth } from '$lib/auth.svelte';
import DiffView from '$lib/components/DiffView.svelte';
import RevisionStatuses from '$lib/components/RevisionStatuses.svelte';
import { useRepositoryWorkspace } from '$lib/repositories/workspace.svelte';

initialiseAuth();
const workspace = useRepositoryWorkspace();
const owner = $derived(page.params.username ?? '');
const slug = $derived(page.params.reponame ?? '');
const revision = $derived(page.params.revision?.toLowerCase() ?? '');
const branch = $derived(page.url.searchParams.get('branch') ?? undefined);
const parent = $derived(page.url.searchParams.get('parent') ?? '');
const repoHref = $derived(`/${encodeURIComponent(owner)}/${encodeURIComponent(slug)}`);
const commitsPath = $derived(`${repoHref}/commits`);
const historyHref = $derived(branch ? `${commitsPath}?${new URLSearchParams({ branch })}` : commitsPath);
function commitHref(pin: string, parent?: string) {
  const params = new URLSearchParams();
  if (branch) params.set('branch', branch);
  if (parent) params.set('parent', parent);
  return `${commitsPath}/${pin}${params.size ? `?${params}` : ''}`;
}
const treeHref = $derived(`${repoHref}?${new URLSearchParams({revision})}`);

function initialFileHref(file: string) {
  const query = new URLSearchParams({ revision, file });
  const slash = file.lastIndexOf('/');
  if (slash > 0) query.set('path', file.slice(0, slash));
  return `${repoHref}?${query}`;
}

let detail = $state<CommitChanges>();
let repoId = $state('');
let error = $state('');
let loading = $state(true);
let attempt = $state(0);

$effect(() => {
  if (authState.status === 'loading' || !owner || !slug) return;
  const pin = revision;
  const requestedParent = parent;
  const requestedBranch = branch;
  const controller = new AbortController();
  // Subscribe to explicit retries independently of route changes.
  void attempt;
  loading = true;
  detail = undefined;
  repoId = '';
  error = '';
  if (!/^[a-f0-9]{64}$/.test(pin)) {
    error = 'Use the full Lore revision to open a commit.';
    loading = false;
    return;
  }
  workspace.repository(owner, slug).then(async (repo) => {
    if (controller.signal.aborted) return;
    if (repo.provisioning_state !== 'active') throw new Error('Repository content is not available.');
    const result = await fetchCommitChanges(repo.id, pin, requestedParent, controller.signal, requestedBranch);
    if (controller.signal.aborted) return;
    repoId = repo.id;
    detail = result;
  }).catch((cause: unknown) => {
    if (!controller.signal.aborted) error = cause instanceof Error ? cause.message : 'Unable to open commit.';
  }).finally(() => {
    if (!controller.signal.aborted) loading = false;
  });
  return () => controller.abort();
});
</script>

<svelte:head>
  <title>{detail ? detail.summary.split('\n')[0] : 'Commit'} · {owner}/{slug} — SourceLab</title>
</svelte:head>

<section class="commit-detail" aria-label="Commit details">
  <a class="back-link" href={historyHref}>← All commits</a>
  {#if loading}
    <p class="panel" role="status">Loading commit…</p>
  {:else if error || !detail}
    <div class="panel" role="alert">
      <h1>Commit unavailable</h1>
      <p>{error || 'The revision could not be loaded.'}</p>
      <button type="button" onclick={() => attempt++}>Try again</button>
    </div>
  {:else}
    <header class="panel">
      <h1>{detail.summary}</h1>
      <span class="sr-only">Full Lore revision: </span><code class="full-revision">{detail.revision}</code>
      <div class="commit-meta">
        {#if detail.author}<span>{detail.author}</span>{/if}
        {#if detail.committed_at}<time datetime={detail.committed_at}>{new Date(detail.committed_at).toLocaleString()}</time>{/if}
        <a href={treeHref}>Browse files at this revision</a>
      </div>
    </header>
    <RevisionStatuses {repoId} {revision} />
    <section aria-labelledby="commit-changes-heading">
      <div class="changes-header">
        <h2 id="commit-changes-heading">Changes</h2>
        {#if detail.parents.length > 0}
          <nav aria-label="Parent revisions">
            {#each detail.parents as pin, index (pin)}
              <span>
                {#if detail.parents.length > 1}
                  <a href={commitHref(revision, index === 0 ? undefined : '2')}
                    aria-current={detail.selected_parent === index + 1 ? 'true' : undefined}>
                    Compare with {index === 0 ? 'first parent' : 'second parent'}
                  </a>
                {:else}<span>Compared with parent</span>{/if}
                <a class="parent-revision" href={commitHref(pin)} aria-label={`Open parent commit ${pin.slice(0, 8)}`}>{pin.slice(0, 8)}</a>
              </span>
            {/each}
          </nav>
        {:else}
          <p>Initial commit. Files added to an empty tree.</p>
        {/if}
      </div>

      {#if detail.change_error}
        <div class="panel" role="status">
          <p>{detail.change_error}</p>
          <button type="button" onclick={() => attempt++}>Reload changes</button>
        </div>
      {:else if detail.comparison}
        {@const result = detail.comparison}
        <p class="change-count">{result.files_changed} changed {result.files_changed === 1 ? 'file' : 'files'} · +{result.additions} · −{result.deletions}</p>
        <DiffView files={result.files} assetComparison={result} />
      {:else if detail.initial_files}
        {#if detail.initial_files.length}
          <p class="change-count">{detail.initial_files.length} added {detail.initial_files.length === 1 ? 'file' : 'files'}. Open a file to view its contents.</p>
          <ul class="initial-files">
            {#each detail.initial_files as name (name)}
              <li><span>Added</span> <a href={initialFileHref(name)}>{name}</a></li>
            {/each}
          </ul>
        {:else}<p>No regular files were added.</p>{/if}
        {#if detail.excluded_links}<p>{detail.excluded_links} linked {detail.excluded_links === 1 ? 'entry is' : 'entries are'} not included. Browse the revision to see its complete tree.</p>{/if}
      {/if}
    </section>
  {/if}
</section>

<style>
  .commit-detail { min-width: 0; margin-block: var(--space-4); }
  a { color: var(--color-signal-1); text-underline-offset: var(--space-1); }
  a:focus-visible, button:focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: 3px; }
  .back-link { display: inline-block; margin-bottom: var(--space-3); }
  .panel, .initial-files { padding: var(--space-4); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-1); }
  h1, h2 { margin: 0 0 var(--space-2); color: var(--color-ink-1); }
  h1 { white-space: pre-wrap; overflow-wrap: anywhere; font: 650 var(--type-title) var(--font-ui); }
  h2 { font: 650 var(--type-subheading) var(--font-ui); }
  p { margin: var(--space-2) 0; color: var(--color-ink-2); }
  .full-revision, .parent-revision { overflow-wrap: anywhere; color: var(--color-ink-2); font: var(--type-caption) var(--font-mono); }
  .parent-revision { color: var(--color-signal-1); }
  .commit-meta, nav, nav > span { display: flex; flex-wrap: wrap; gap: var(--space-2) var(--space-3); align-items: baseline; }
  .commit-meta { margin-top: var(--space-3); overflow-wrap: anywhere; color: var(--color-ink-2); }
  .changes-header { margin-top: var(--space-4); }
  nav > span { border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); padding: var(--space-2); }
  nav a[aria-current] { font-weight: 650; }
  .initial-files { list-style: none; margin: var(--space-3) 0 0; }
  li { display: flex; gap: var(--space-3); align-items: baseline; overflow-wrap: anywhere; }
  li + li { margin-top: var(--space-2); }
  li span { color: var(--color-ink-2); }
</style>
