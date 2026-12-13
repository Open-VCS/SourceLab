<script lang="ts">
  import type { Snippet } from 'svelte';
  import type { Repository } from '$lib/api/repos';
  import Icon from '$lib/components/Icon.svelte';

  let {
    repository, repositoryHref, commitsHref, historyTotal, branchCount,
    readmeHref, licenseHref, licensePath, canEdit, starCount, recentContributors = [], canReport = false, children,
  }: {
    repository: Repository;
    repositoryHref: string;
    commitsHref: string;
    historyTotal: number | null;
    branchCount: number;
    readmeHref?: string;
    licenseHref?: string;
    licensePath?: string;
    canEdit?: boolean;
    starCount?: number;
    recentContributors?: string[];
    canReport?: boolean;
    children?: Snippet;
  } = $props();

  const formatCount = new Intl.NumberFormat();
  const formatDate = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeZone: 'UTC' });
  const createdDate = $derived(Number.isNaN(Date.parse(repository.created_at))
    ? null : formatDate.format(new Date(repository.created_at)));
  const website = $derived(safeWebsite(repository.website));
  const topics = $derived(repository.topics ?? []);

  function safeWebsite(value: string | undefined): URL | undefined {
    if (!value) return;
    try {
      const url = new URL(value);
      if ((url.protocol === 'https:' || url.protocol === 'http:') && !url.username && !url.password) return url;
    } catch { /* Omit malformed metadata instead of creating a broken link. */ }
    return undefined;
  }
</script>

<aside class="overview" aria-labelledby="repository-about-title">
  <section class="about">
    <div class="about-title">
      <h2 id="repository-about-title">About</h2>
      {#if canEdit}
        <a class="edit" href={`${repositoryHref}/settings#general`} aria-label="Edit repository About"><Icon name="settings" /></a>
      {/if}
    </div>
    {#if repository.description}<p>{repository.description}</p>{/if}
    {#if website}
      <a class="website" href={website.href} rel="nofollow noopener noreferrer">
        <Icon name="arrow-right" /><span>{website.host}{website.pathname === '/' ? '' : website.pathname}</span>
      </a>
    {/if}
    {#if topics.length}
      <ul class="topics" aria-label="Topics">
        {#each topics as topic (topic)}<li>{topic}</li>{/each}
      </ul>
    {/if}
    {#if readmeHref || licenseHref || historyTotal !== null || branchCount > 0 || starCount !== undefined || canReport || canEdit}
      <ul class="resources" aria-label="Repository resources">
        {#if readmeHref}
          <li><a href={readmeHref}><Icon name="file-text" /> <span>README</span></a></li>
        {/if}
        {#if licenseHref}
          <li><a href={licenseHref} title={licensePath}><Icon name="file-text" /> <span>License file</span></a></li>
        {/if}
        {#if historyTotal !== null}
          <li><a href={commitsHref}><Icon name="commit" /> <span>Activity <small>{formatCount.format(historyTotal)} {historyTotal === 1 ? 'commit' : 'commits'}</small></span></a></li>
        {/if}
        {#if branchCount > 0}
          <li><a href={`${repositoryHref}/branches`}><Icon name="branch" /> <span>{formatCount.format(branchCount)} {branchCount === 1 ? 'branch' : 'branches'}</span></a></li>
        {/if}
        {#if starCount !== undefined}
          <li><span class="stat"><Icon name="star" /> <span>{formatCount.format(starCount)} {starCount === 1 ? 'star' : 'stars'}</span></span></li>
        {/if}
        {#if canEdit}
          <li><a href={`${repositoryHref}/audit-log`}><Icon name="file-text" /> <span>Audit log</span></a></li>
        {/if}
        {#if canReport}
          <li><a href={`${repositoryHref}/report`}><Icon name="file-text" /> <span>Report repository</span></a></li>
        {/if}
      </ul>
    {/if}
    {#if createdDate}<p class="created">Created <time datetime={repository.created_at}>{createdDate}</time></p>{/if}
  </section>
  {#if recentContributors.length}
    <section class="contributors" aria-labelledby="recent-contributors-title">
      <h3 id="recent-contributors-title">Recent contributors</h3>
      <ul>
        {#each recentContributors as contributor (contributor)}<li>{contributor}</li>{/each}
      </ul>
      <a href={commitsHref}>See commit history</a>
    </section>
  {/if}
  {@render children?.()}
</aside>

<style>
  .overview { position: sticky; top: var(--space-5); display: grid; align-self: start; gap: var(--space-4); min-width: 0; color: var(--color-ink-2); font: var(--type-meta) var(--font-ui); }
  .about { display: grid; gap: var(--space-3); min-width: 0; padding: var(--space-2) 0 var(--space-3); border-bottom: var(--border-width) solid var(--repo-border); }
  .about-title { display: flex; align-items: center; justify-content: space-between; min-width: 0; }
  h2, h3 { margin: 0; color: var(--color-ink-1); font: 680 var(--type-body) var(--font-ui); }
  p { margin: 0; overflow-wrap: anywhere; }
  .edit { display: grid; place-items: center; width: 30px; height: 30px; padding: var(--space-1); border-radius: var(--radius-control); }
  .edit:hover { background: var(--color-surface-selected); }
  .topics, .resources { display: grid; gap: var(--space-2); margin: 0; padding: 0; list-style: none; }
  .resources { padding-block: var(--space-2); }
  .topics { display: flex; flex-wrap: wrap; }
  .topics li { min-width: 0; padding: var(--space-1) var(--space-2); border-radius: var(--radius-pill); color: var(--color-signal-1); background: var(--color-surface-selected); font-size: var(--type-caption); overflow-wrap: anywhere; }
  .website, .resources a, .stat { display: flex; align-items: center; gap: var(--space-2); min-width: 0; min-height: 25px; text-decoration: none; overflow-wrap: anywhere; }
  .website { color: var(--color-signal-1); }
  .resources a:hover, .website:hover { text-decoration: underline; }
  .resources small { display: block; color: var(--color-ink-3); font-size: var(--type-caption); }
  .contributors { min-width: 0; padding-bottom: var(--space-3); border-bottom: var(--border-width) solid var(--repo-border); }
  .contributors ul { display: grid; gap: var(--space-1); margin: var(--space-2) 0; padding: 0; list-style: none; overflow-wrap: anywhere; }
  .contributors a { display: inline-block; padding-block: var(--space-1); color: var(--color-signal-1); }
  .created { color: var(--color-ink-3); font-size: var(--type-caption); }
  .overview :global(svg) { flex: none; }
  @media (max-width: 620px) {
    .overview { position: static; margin-top: var(--space-4); padding: var(--space-3); border: var(--border-width) solid var(--repo-border); border-radius: var(--radius-control); }
    .resources a, .website, .edit { min-height: 32px; }
  }
</style>
