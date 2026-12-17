<script lang="ts">
  import { page } from '$app/state';
  import { untrack } from 'svelte';
  import { buildCodeSearch, codeSearchStatus, searchCode, type CodeSearchState, type CodeSearchResults } from '$lib/api/code-search';
  import { fetchRepositoryBranches, type RepositoryBranch } from '$lib/api/lore';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import { useRepositoryWorkspace } from '$lib/repositories/workspace.svelte';

  const workspace = useRepositoryWorkspace();
  initialiseAuth();
  const owner = $derived(page.params.username ?? '');
  const name = $derived(page.params.reponame ?? '');
  const repoHref = $derived(`/${encodeURIComponent(owner)}/${encodeURIComponent(name)}`);
  let repo = $state('');
  let branches = $state<RepositoryBranch[]>([]);
  let branch = $state('');
  let busy = $state(false);
  let loaded = $state(false);
  let query = $state('');
  let folderEntry = $state('');
  let folder = $state('');
  let error = $state('');
  let status = $state<CodeSearchState>();
  let results = $state<CodeSearchResults>();
  let generation = 0;
  let timer: ReturnType<typeof setTimeout> | undefined;
  const selected = $derived(branches.find((item) => item.id === branch));
  const validQuery = $derived(Array.from(query).length >= 3 && Array.from(query).length <= 128 && !!query.trim());

  function reset() {
    generation++;
    if (timer) clearTimeout(timer);
    busy = false;
    status = undefined;
    results = undefined;
    error = '';
  }

  async function loadBranches(ownerName: string, slug: string) {
    const previous = untrack(() => branch);
    reset();
    const current = generation;
    loaded = false;
    branches = [];
    branch = '';
    repo = '';
    try {
      const repository = await workspace.repository(ownerName, slug);
      const catalog = await fetchRepositoryBranches(repository.id);
      if (generation !== current) return;
      repo = repository.id;
      branches = catalog.branches;
      branch = branches.find((value) => value.id === previous)?.id ?? branches.find((value) => value.current)?.id ?? branches[0]?.id ?? '';
      loaded = true;
      if (branch) await inspect();
    } catch (cause) {
      if (generation === current) error = cause instanceof Error ? cause.message : 'Could not list native branches.';
    }
  }

  $effect(() => {
    if (owner && name && authState.isAuthenticated) {
      folderEntry = '';
      folder = '';
      void loadBranches(owner, name);
    }
    else {
      reset();
      branches = [];
      branch = '';
      repo = '';
    }
    return () => { generation++; if (timer) clearTimeout(timer); };
  });

  function applyFolder(event: SubmitEvent) {
    event.preventDefault();
    const entry = folderEntry.replace(/\/$/, '');
    if (folderEntry.startsWith('/') || entry.includes('\\') ||
      (entry && entry.split('/').some((part) => !part || part === '.' || part === '..')) ||
      (entry && entry.split('/').length > 8) || new TextEncoder().encode(entry).length > 256) {
      error = 'Enter a repository-relative folder of at most eight levels and 256 bytes.';
      return;
    }
    if (folder === entry) return;
    folder = entry;
    folderEntry = entry;
    reset();
    void inspect();
  }

  function pin(branch: RepositoryBranch) {
    return { branch_id: branch.id, revision: branch.revision, ...(folder ? { folder } : {}) };
  }

  function matchesIndex(found: CodeSearchState, current: ReturnType<typeof pin>) {
    return found.revision === current.revision && found.folder === (current.folder ?? '');
  }

  async function inspect() {
    if (!selected || !repo) return;
    const current = generation;
    busy = true;
    error = '';
    try {
      const scope = pin(selected);
      const found = await codeSearchStatus(repo, scope);
      if (generation !== current) return;
      if (!matchesIndex(found, scope)) throw Error('The index did not match the selected revision and folder.');
      status = found;
      if (found.stage === 'building') timer = setTimeout(() => { void inspect(); }, 2400);
    } catch (cause) {
      if (generation === current) { status = undefined; results = undefined; error = cause instanceof Error ? cause.message : 'Unable to check code search.'; }
    } finally {
      if (generation === current) busy = false;
    }
  }

  async function build() {
    if (!selected || !repo || busy) return;
    const current = generation;
    busy = true;
    error = '';
    results = undefined;
    try {
      const scope = pin(selected);
      const next = await buildCodeSearch(repo, scope);
      if (generation !== current) return;
      if (!matchesIndex(next, scope)) throw Error('The index did not match the selected revision and folder.');
      status = next;
      if (next.stage === 'building') timer = setTimeout(() => { void inspect(); }, 2400);
    } catch (cause) {
      if (generation === current) error = cause instanceof Error ? cause.message : 'Unable to build code search.';
    } finally {
      if (generation === current) busy = false;
    }
  }

  async function run(event: SubmitEvent) {
    event.preventDefault();
    if (!selected || !repo || busy || !validQuery) return;
    const current = generation;
    busy = true;
    error = '';
    results = undefined;
    try {
      const scope = pin(selected);
      const next = await searchCode(repo, scope, query);
      if (generation !== current) return;
      if (!matchesIndex(next, scope)) throw Error('Search results were returned for another revision or folder.');
      results = next;
    } catch (cause) {
      if (generation === current) error = cause instanceof Error ? cause.message : 'Unable to search this revision.';
    } finally {
      if (generation === current) busy = false;
    }
  }

  function resultHref(pin: string, file: string, line: number) {
    const query = new URLSearchParams({ file, revision: pin, line: String(line) });
    const slash = file.lastIndexOf('/');
    if (slash > 0) query.set('path', file.slice(0, slash));
    return `${repoHref}?${query}#L${line}`;
  }
</script>

<svelte:head><title>Code search · SourceLab</title></svelte:head>

<section class="search-page" aria-labelledby="code-search-title">
  <header>
    <a href={repoHref}>Back to code</a>
    <h1 id="code-search-title">Code search</h1>
    <p>Search the ordinary text files at the verified tip of one native Lore branch. File names remain searchable with Find file.</p>
  </header>
  {#if error}<p class="error" role="alert">{error}</p>{/if}
  {#if authState.status === 'anonymous'}
    <a href={`/sign-in?return_to=${encodeURIComponent(`${repoHref}/code-search`)}`}>Sign in to search code</a>
  {:else if authState.isAuthenticated}
    <div class="controls">
      <label>Branch
        <select bind:value={branch} disabled={!branches.length} onchange={() => { reset(); void inspect(); }}>
          {#each branches as item (item.id)}<option value={item.id}>{item.category ? `${item.category}/` : ''}{item.name}</option>{/each}
        </select>
      </label>
      <button type="button" onclick={() => loadBranches(owner,name)}>Refresh branches</button>
    </div>
    {#if selected}
      <form class="controls" onsubmit={applyFolder}>
        <label>Limit to folder <input type="text" bind:value={folderEntry} maxlength="256" placeholder="e.g. Source/Game" /></label>
        <button type="submit" disabled={!selected}>Apply folder</button>
      </form>
      <p>Scope: <strong>{folder || 'Entire repository'}</strong>. Leave the folder blank to search the whole tree.</p>
      <p>Selected revision <code>{selected.revision}</code></p>
      {#if status?.stage === 'building'}
        <p role="status">Building your private index…</p>
      {:else if status?.stage === 'ready'}
        <p role="status">Indexed {status.coverage.indexed} files ({status.coverage.source_bytes} source bytes). {status.coverage.excluded} excluded; {status.coverage.limited} affected by limits.</p>
        {#if status.coverage.excluded || status.coverage.limited}<p>Coverage is partial. Linked content, binary files, and files outside the budget are not searchable.</p>{/if}
        <form class="controls" onsubmit={run}>
          <label>Search text <input type="search" bind:value={query} maxlength="256" placeholder="e.g. std::vector" /></label>
          <button type="submit" disabled={busy || !validQuery}>Search code</button>
        </form>
        <p>Case-sensitive literal search, 3–128 characters. Results point to the first matching line in each file.</p>
      {:else if status?.stage === 'missing' || status?.stage === 'failed'}
        {#if status.stage === 'failed'}<p role="alert">The index could not be built. Check that the folder belongs to this repository, or narrow the scope if the tree exceeds the time or index budget.</p>{/if}
        <button type="button" disabled={busy} onclick={build}>Build index</button>
        <p>Each temporary index is limited to 300 files and 4 MiB of source; files over 128 KiB are skipped.</p>
      {:else if busy}
        <p role="status">Checking the pinned revision…</p>
      {/if}
    {:else if loaded}
      <p>No active native branch is available.</p>
    {/if}
  {/if}
  {#if authState.isAuthenticated && results}
    <section aria-label="Code search results">
      <h2>{results.items.length ? 'Matching files' : 'No matches in the indexed files'}</h2>
      {#if results.truncated}<p>Showing the first 50 matching files. Narrow your search or choose a folder to see other matches.</p>{/if}
      <ul>
        {#each results.items as hit (hit.path)}
          <li>
            <a href={resultHref(results.revision,hit.path,hit.line)}>{hit.path}:{hit.line}</a>
            <pre>{hit.text}</pre>
          </li>
        {/each}
      </ul>
    </section>
  {/if}
</section>

<style>
  .search-page, header { display: grid; min-width: 0; gap: var(--space-3); }
  .search-page { padding: var(--space-4); color: var(--color-ink-1); }
  h1,h2,p { margin: 0; }
  h1 { font: 650 var(--type-display) var(--font-ui); }
  h2 { font: 650 var(--type-body) var(--font-ui); }
  p { color: var(--color-ink-2); overflow-wrap: anywhere; }
  .error { color: var(--color-status-error); }
  .controls { display: flex; align-items: end; gap: var(--space-2); flex-wrap: wrap; min-width: 0; }
  label { display: grid; gap: var(--space-1); min-width: 0; max-width: 100%; }
  input, select, button { box-sizing: border-box; min-width: 0; min-height: 40px; max-width: 100%; width: fit-content; padding: var(--space-1) var(--space-2); color: var(--color-ink-1); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-1); font: var(--type-body) var(--font-ui); }
  button:disabled { opacity: .55; }
  a { color: var(--color-signal-1); overflow-wrap: anywhere; }
  ul { display: grid; gap: var(--space-2); list-style: none; padding: 0; }
  li { min-width: 0; border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); background: var(--color-surface-2); padding: var(--space-2); }
  pre { margin: var(--space-2) 0 0; white-space: pre-wrap; overflow-wrap: anywhere; }
</style>
