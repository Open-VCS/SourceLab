<script lang="ts">
  import { goto } from '$app/navigation';
  import { page } from '$app/state';
  import { repositoryResponseSchema } from '$lib/api/repos';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  // biome-ignore lint/correctness/noUnusedImports: referenced by the Svelte template
  import Icon from '$lib/components/Icon.svelte';

  export const prerender = false;
  initialiseAuth();

  const repoId = $derived(page.params.id);
  // biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
  let loading = $state(true);
  // biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
  let error = $state<string | null>(null);
  let repository = $state<{
    id: string;
    slug: string;
    visibility: string;
    created_at: string;
  } | null>(null);

  // biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
  const files = [
    { name: '.gitignore', type: 'file', updated: '2 hours ago' },
    { name: 'Cargo.toml', type: 'file', updated: '3 hours ago' },
    { name: 'README.md', type: 'file', updated: '1 day ago' },
    { name: 'src', type: 'dir', updated: '2 hours ago' },
    { name: 'tests', type: 'dir', updated: '5 hours ago' },
  ] as const;

  // biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
  const readme = $derived([
    `# ${repository?.slug ?? 'Repository'}`,
    '',
    'This is a placeholder README. The actual README content will be loaded from the repository.',
    '',
    '## Getting Started',
    '',
    '```bash',
    '# Clone the repository',
    `git clone https://example.com/${repository?.slug ?? 'repository'}.git`,
    '',
    '# Navigate to the directory',
    `cd ${repository?.slug ?? 'repository'}`,
    '```',
    '',
    '## License',
    '',
    'MIT',
  ].join('\n'));

  $effect(() => {
    if (authState.status === 'anonymous') void goto('/sign-in', { replaceState: true });
  });

  $effect(() => {
    if (!authState.isAuthenticated || !repoId) return;
    loading = true;
    error = null;
    fetch(`/api/v1/repos/${repoId}`, { credentials: 'same-origin' })
      .then((res) => {
        if (!res.ok) throw new Error('Repository not found');
        return res.json();
      })
      .then((data: unknown) => {
        repository = repositoryResponseSchema.parse(data);
      })
      .catch((cause: unknown) => {
        error = cause instanceof Error ? cause.message : 'Failed to load repository';
      })
      .finally(() => {
        loading = false;
      });
  });
</script>

<svelte:head>
  <title>{repository?.slug ?? 'Repository'} — SourceLab</title>
</svelte:head>

{#if authState.status === 'loading' || loading}
  <div class="repo-loading" role="status">Loading repository…</div>
{:else if error}
  <div class="repo-error" role="alert">
    <h1>Repository not found</h1>
    <p>{error}</p>
    <a href="/dashboard">Back to dashboard</a>
  </div>
{:else if repository}
  <div class="repo-page">
    <header class="repo-header">
      <div class="repo-header__main">
        <div class="repo-title">
          <Icon name="folder" />
          <span class="repo-owner">{authState.user?.username ?? 'owner'}</span>
          <span class="repo-separator">/</span>
          <h1>{repository.slug}</h1>
          <span class="visibility-badge visibility-badge--{repository.visibility}">{repository.visibility}</span>
        </div>
        <div class="repo-actions">
          <button class="button" type="button"><Icon name="folder" /> Code</button>
          <button class="button" type="button"><Icon name="file-text" /> Issues</button>
        </div>
      </div>
      <p class="repo-description">No description provided.</p>
    </header>

    <nav class="repo-tabs" aria-label="Repository navigation">
      <a class="repo-tab repo-tab--active" aria-current="page" href="/repos/{repoId}"><Icon name="file-text" /> Code</a>
      <a class="repo-tab" href="/repos/{repoId}/issues"><Icon name="file-text" /> Issues <span class="tab-count">0</span></a>
      <a class="repo-tab" href="/repos/{repoId}/pulls"><Icon name="arrow-right" /> Pull requests <span class="tab-count">0</span></a>
    </nav>

    <div class="repo-layout">
      <main class="repo-main">
        <section class="file-browser" aria-labelledby="files-heading">
          <div class="file-browser__header">
            <h2 id="files-heading"><Icon name="folder" /> main</h2>
            <span>0 commits</span>
          </div>
          <div class="file-list">
            {#each files as file}
              <div class="file-row">
                <span class="file-icon"><Icon name={file.type === 'dir' ? 'folder' : 'file-text'} /></span>
                <span class="file-name">{file.name}</span>
                <span class="file-message">Update {file.name}</span>
                <span class="file-meta">{file.updated}</span>
              </div>
            {/each}
          </div>
        </section>

        <section class="readme" aria-labelledby="readme-heading">
          <h2 id="readme-heading"><Icon name="file-text" /> README.md</h2>
          <div class="readme__content"><pre>{readme}</pre></div>
        </section>
      </main>

      <aside class="repo-sidebar">
        <section class="sidebar-section">
          <h2>About</h2>
          <p class="sidebar-description">No description provided.</p>
          <div class="sidebar-meta"><span><Icon name="folder" /> <strong>0</strong> stars</span><span><Icon name="folder" /> <strong>0</strong> forks</span></div>
        </section>
        <section class="sidebar-section"><h2>Contributors</h2><p class="sidebar-empty">No contributors yet</p></section>
        <section class="sidebar-section"><h2>Releases</h2><p class="sidebar-empty">No releases published</p></section>
        <section class="sidebar-section">
          <h2>Languages</h2>
          <div class="language-bar"><span class="language-dot"></span><span>Rust</span><span class="language-percent">100%</span></div>
        </section>
      </aside>
    </div>
  </div>
{/if}

<style>
  .repo-loading, .repo-error { display: grid; min-height: 50vh; place-items: center; color: var(--color-ink-3); font: var(--type-body) var(--font-ui); }
  .repo-error { text-align: center; gap: var(--space-4); }
  .repo-error h1 { margin: 0; color: var(--color-ink-1); font: 650 var(--type-title) var(--font-ui); }
  .repo-error a, .repo-owner { color: var(--color-signal-1); }
  .repo-page { width: min(var(--layout-forge), calc(100% - var(--space-6) * 2)); margin: var(--space-8) auto var(--space-16); }
  .repo-header { padding-bottom: var(--space-5); border-bottom: 1px solid var(--color-line-1); }
  .repo-header__main, .repo-title, .repo-actions, .repo-tab, .file-browser__header, .readme h2, .language-bar { display: flex; align-items: center; }
  .repo-header__main { justify-content: space-between; gap: var(--space-4); flex-wrap: wrap; }
  .repo-title { gap: var(--space-2); color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .repo-title h1 { margin: 0; color: var(--color-ink-1); font: 650 var(--type-title) var(--font-ui); }
  .repo-separator { color: var(--color-ink-3); }
  .repo-description { margin: var(--space-3) 0 0 1.5rem; color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .visibility-badge { padding: var(--space-1) var(--space-2); border: 1px solid var(--color-line-1); border-radius: var(--radius-pill); font: 500 var(--type-caption) var(--font-ui); }
  .visibility-badge--public { color: var(--color-signal-1); border-color: var(--color-signal-1); }
  .visibility-badge--private { color: var(--color-ink-2); }
  .repo-actions { gap: var(--space-2); }
  .button { display: inline-flex; align-items: center; gap: var(--space-2); min-height: 40px; padding: var(--space-2) var(--space-3); border: 1px solid var(--color-line-1); border-radius: var(--radius-control); color: var(--color-ink-2); background: var(--color-surface-1); font: 500 var(--type-caption) var(--font-ui); cursor: pointer; }
  .button:hover { border-color: var(--color-line-2); background: var(--color-surface-3); }
  .repo-tabs { display: flex; gap: var(--space-1); overflow-x: auto; padding: var(--space-4) 0; border-bottom: 1px solid var(--color-line-1); }
  .repo-tab { flex: 0 0 auto; gap: var(--space-2); min-height: 40px; padding: var(--space-2) var(--space-3); border-radius: var(--radius-control); color: var(--color-ink-2); font: 500 var(--type-body) var(--font-ui); text-decoration: none; }
  .repo-tab:hover, .repo-tab--active { color: var(--color-signal-1); background: var(--color-surface-selected); }
  .tab-count { padding: var(--space-1) var(--space-2); border-radius: var(--radius-pill); background: var(--color-surface-3); font: var(--type-caption) var(--font-mono); }
  .repo-tab:focus-visible, .button:focus-visible, .repo-error a:focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: 4px; }
  .repo-layout { display: grid; grid-template-columns: minmax(0, 1fr) 280px; gap: var(--space-8); padding-top: var(--space-6); }
  .repo-main { min-width: 0; }
  .file-browser, .readme { overflow: hidden; border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); }
  .file-browser__header { justify-content: space-between; padding: var(--space-3) var(--space-4); border-bottom: 1px solid var(--color-line-1); color: var(--color-ink-3); background: var(--color-surface-1); font: var(--type-caption) var(--font-ui); }
  .file-browser__header h2 { display: flex; align-items: center; gap: var(--space-2); margin: 0; color: var(--color-ink-1); font: 500 var(--type-body) var(--font-ui); }
  .file-list, .readme__content { background: var(--color-surface-2); }
  .file-row { display: grid; grid-template-columns: 24px minmax(120px, 1fr) minmax(120px, 1fr) auto; gap: var(--space-3); align-items: center; min-height: 40px; padding: var(--space-2) var(--space-4); border-bottom: 1px solid var(--color-line-1); font: var(--type-meta) var(--font-ui); }
  .file-row:last-child { border-bottom: 0; }
  .file-row:hover { background: var(--color-surface-1); }
  .file-icon { color: var(--color-signal-1); }
  .file-name { color: var(--color-ink-1); font-family: var(--font-mono); }
  .file-message, .file-meta { overflow: hidden; color: var(--color-ink-3); text-overflow: ellipsis; white-space: nowrap; }
  .file-meta { font-size: var(--type-caption); }
  .readme { margin-top: var(--space-6); }
  .readme h2 { gap: var(--space-2); margin: 0; padding: var(--space-3) var(--space-4); border-bottom: 1px solid var(--color-line-1); color: var(--color-ink-1); background: var(--color-surface-1); font: 500 var(--type-body) var(--font-ui); }
  .readme__content { padding: var(--space-6); }
  .readme pre { max-width: var(--layout-reading); margin: 0; white-space: pre-wrap; color: var(--color-ink-2); font: var(--type-body) var(--font-ui); line-height: 1.6; }
  .repo-sidebar { display: grid; align-self: start; gap: var(--space-6); }
  .sidebar-section h2 { margin: 0 0 var(--space-3); padding-bottom: var(--space-3); border-bottom: 1px solid var(--color-line-1); color: var(--color-ink-1); font: 600 var(--type-body) var(--font-ui); }
  .sidebar-description, .sidebar-empty { margin: 0; color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .sidebar-empty { color: var(--color-ink-3); font-size: var(--type-caption); }
  .sidebar-meta { display: flex; gap: var(--space-4); margin-top: var(--space-3); color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .sidebar-meta strong { color: var(--color-ink-1); }
  .language-bar { gap: var(--space-2); color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
  .language-dot { width: 12px; height: 12px; border-radius: 50%; background: var(--color-status-attention); }
  .language-percent { margin-left: auto; color: var(--color-ink-3); }
  @media (max-width: 1024px) { .repo-layout { grid-template-columns: 1fr; } .repo-sidebar { order: -1; grid-template-columns: repeat(2, minmax(0, 1fr)); } }
  @media (max-width: 640px) { .repo-page { width: calc(100% - var(--space-4) * 2); margin-top: var(--space-4); } .repo-title h1 { font-size: 26px; } .repo-description { margin-left: 0; } .repo-sidebar { grid-template-columns: 1fr; gap: var(--space-5); } .file-row { grid-template-columns: 24px minmax(0, 1fr) auto; min-height: 40px; } .file-message { display: none; } .readme__content { padding: var(--space-4); } }
</style>
