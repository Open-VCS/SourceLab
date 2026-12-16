<script lang="ts">
  import { type Snippet, tick } from 'svelte';
  import Icon from './Icon.svelte';

  type Repository = { id: string; title: string; description?: string; href: string };
  type Props = {
    name: string;
    slug: string;
    repositories: readonly Repository[];
    hasMore: boolean;
    loadingMore: boolean;
    onLoadMore: () => Promise<void>;
    moreError?: string;
    preview?: boolean;
    readme?: Snippet;
  };

  let { name, slug, repositories, hasMore, loadingMore, onLoadMore, moreError, preview = false, readme }: Props = $props();
  const titleId = $props.id();
  let heading = $state<HTMLHeadingElement>();
  let list = $state<HTMLUListElement>();
  let appending = $state(false);
  const busy = $derived(loadingMore || appending);

  async function loadMore(trigger: HTMLButtonElement): Promise<void> {
    if (busy) return;
    const firstNewIndex = repositories.length;
    appending = true;
    try {
      await onLoadMore();
      await tick();
      if (moreError || document.activeElement !== trigger) return;
      const firstNew = list?.children.item(firstNewIndex)?.querySelector('a');
      // The last page removes the trigger. Place focus on an appended repo,
      // or the results heading if nothing was appended.
      (firstNew ?? (!hasMore ? heading : undefined))?.focus();
    } finally {
      appending = false;
    }
  }
  const monogram = $derived((name.trim() || slug).split(/\s+/u).slice(0, 2)
    .map((word) => Array.from(word)[0] ?? '').join('').toUpperCase() || '•');
</script>

<div class="public-view">
  <header class="identity">
    <span class="monogram" aria-hidden="true">{monogram}</span>
    <div class="identity-text">
      <p class="eyebrow">Team</p>
      <h1>{name}</h1>
      <p class="slug">/{slug}</p>
    </div>
    {#if preview}
      <span class="preview">Public preview</span>
    {/if}
  </header>

  {@render readme?.()}

  <section class="repositories" aria-labelledby={titleId} aria-busy={busy}>
    <div class="section-heading">
      <h2 id={titleId} bind:this={heading} tabindex="-1">Public repositories</h2>
    </div>
    {#if repositories.length}
      <ul bind:this={list}>
        {#each repositories as repository (repository.id)}
          <li class="repository">
            <div class="repository-icon"><Icon name="folder" /></div>
            <div class="repository-content">
              <h3><a href={repository.href}>{repository.title}</a></h3>
              {#if repository.description?.trim()}
                <p>{repository.description}</p>
              {/if}
            </div>
            <span class="visibility">Public</span>
          </li>
        {/each}
      </ul>
    {:else}
      <p class="empty">This team hasn’t published any repositories yet.</p>
    {/if}
    {#if hasMore || busy || moreError}
      <div class="pagination">
        {#if moreError}<p role="alert">{moreError}</p>{/if}
        <button type="button" aria-disabled={busy || undefined} onclick={(event) => void loadMore(event.currentTarget)}>
          {busy ? 'Loading repositories…' : moreError ? 'Retry loading repositories' : 'Load more repositories'}
        </button>
      </div>
    {/if}
  </section>
</div>

<style>
  .public-view { display: grid; gap: var(--space-6); min-width: 0; }
  .identity {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--space-4) var(--space-5);
    padding: clamp(var(--space-4), 3vw, var(--space-8));
    border: var(--border-width) solid var(--color-line-1);
    border-radius: var(--radius-panel);
    background: linear-gradient(125deg, var(--color-surface-selected), var(--color-surface-1) 70%);
  }
  .monogram {
    display: grid;
    flex: none;
    width: clamp(52px, 9vw, 72px);
    aspect-ratio: 1;
    place-items: center;
    border: var(--border-width) solid var(--color-line-2);
    border-radius: var(--radius-panel);
    background: var(--color-surface-3);
    color: var(--color-signal-1);
    font: 650 var(--type-heading) var(--font-ui);
  }
  .identity-text { flex: 1 1 150px; min-width: 0; overflow-wrap: anywhere; }
  .eyebrow { margin: 0 0 var(--space-1); color: var(--color-ink-2); font: 650 var(--type-overline) var(--font-ui); letter-spacing: .09em; text-transform: uppercase; }
  h1 { margin: 0; color: var(--color-ink-1); font: 700 clamp(1.4rem, 4vw, 2rem) / 1.2 var(--font-ui); }
  .slug { margin: var(--space-1) 0 0; color: var(--color-ink-2); font: var(--type-meta) var(--font-mono); }
  .preview, .visibility { padding: var(--space-1) var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-pill); color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
  .preview { background: var(--color-surface-2); }
  .repositories { min-width: 0; border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-1); }
  .section-heading { padding: var(--space-4); border-bottom: var(--border-width) solid var(--color-line-1); }
  h2 { margin: 0; color: var(--color-ink-1); font: 650 var(--type-subheading) var(--font-ui); }
  ul { margin: 0; padding: 0; list-style: none; }
  .repository { display: grid; grid-template-columns: auto minmax(0, 1fr) auto; align-items: start; gap: var(--space-3); padding: var(--space-4); }
  .repository + .repository, .pagination { border-top: var(--border-width) solid var(--color-line-1); }
  .repository-icon { display: grid; place-items: center; width: 30px; aspect-ratio: 1; border-radius: var(--radius-control); background: var(--color-surface-selected); color: var(--color-signal-1); }
  .repository-content { min-width: 0; overflow-wrap: anywhere; }
  h3 { margin: 0; font: 650 var(--type-body-lg) var(--font-ui); }
  a { color: var(--color-signal-1); text-decoration: none; text-underline-offset: .2em; }
  a:hover { text-decoration: underline; }
  .repository p { margin: var(--space-1) 0 0; color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .empty, .pagination { padding: var(--space-4); }
  .empty { margin: 0; color: var(--color-ink-2); }
  .pagination { display: grid; justify-items: center; gap: var(--space-2); }
  .pagination p { overflow-wrap: anywhere; margin: 0; text-align: center; color: var(--color-status-error); }
  button { min-height: 40px; padding: var(--space-2) var(--space-4); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-3); color: var(--color-ink-1); font: 600 var(--type-body) var(--font-ui); }
  button:not([aria-disabled='true']) { cursor: pointer; }
  button:not([aria-disabled='true']):hover { border-color: var(--color-signal-1); }
  button[aria-disabled='true'] { cursor: wait; opacity: .65; }
  a:focus-visible, button:focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: 3px; }

  @media (max-width: 420px) {
    .repository { gap: var(--space-2); }
    .repository-icon { width: 24px; }
  }
</style>
