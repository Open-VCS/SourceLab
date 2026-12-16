<script lang="ts">
  import { goto } from '$app/navigation';
  import { tick } from 'svelte';
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  import { createWikiHome, getWikiHistory, getWikiPage, getWikiRevision, setWikiEnabled, updateWikiPage, wikiAttachmentHref, type WikiHome } from '$lib/api/repository-wiki';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import { isRequestAccessDenied, RequestStatusError } from '$lib/api/request';
  import { wikiAttachmentLink } from '$lib/repositories/wiki-attachments';
  import MarkdownComposer from '$lib/components/MarkdownComposer.svelte';
  import MarkdownView from '$lib/components/MarkdownView.svelte';
  import WikiHistoryPanel from '$lib/components/WikiHistoryPanel.svelte';
  import SettingsPanel from '$lib/components/SettingsPanel.svelte';
  import { validWikiPagePath, wikiMarkdownLink } from '$lib/repositories/wiki-markdown';
  import { useRepositoryWorkspace } from '$lib/repositories/workspace.svelte';
  import WikiPageNavigation from '$lib/components/WikiPageNavigation.svelte';

  initialiseAuth();
  const workspace = useRepositoryWorkspace();
  let home = $state<WikiHome>();
  let id = $state('');
  let markdown = $state('');
  let editingRevision = $state('');
  let creatingPage = $state(false);
  let newPage = $state('');
  const newPageValid = $derived(validWikiPagePath(newPage) && newPage.toLowerCase() !== 'home.md');
  const draftIsStale = $derived(Boolean(editingRevision && home?.revision !== editingRevision));
  let error = $state('');
  let notice = $state('');
  let loading = $state(true);
  let saving = $state(false);
  let showingHistory = $state(false);
  let composer = $state<ReturnType<typeof MarkdownComposer>>();
  let pathField = $state<HTMLInputElement>();
  let editButton = $state<HTMLButtonElement>();
  let newPageButton = $state<HTMLButtonElement>();
  let requestSequence = 0;
  const refreshInterval = 20_000;
  const wikiIsOpen = $derived(home?.state === 'active');
  const owner = $derived(page.params.username ?? '');
  const slug = $derived(page.params.reponame ?? '');
  const selected = $derived(page.url.searchParams.get('page') || 'Home.md');
  const pageTitle = $derived(selected.slice(0, -3));
  const context = $derived(JSON.stringify([owner, slug, authState.status, authState.user?.id, selected]));

  const wikiRoute = $derived(resolve('/[username]/[reponame]/wiki', { username: owner, reponame: slug }));

  function wikiLink(file: string, route = wikiRoute) {
    return file === 'Home.md' ? route : `${route}?${new URLSearchParams({ page: file })}`;
  }

  const relativeLink = $derived.by(() => {
    const file = creatingPage && newPageValid ? newPage : selected;
    const route = wikiRoute;
    const repository = id;
    const revision = home?.state === 'active' ? home.revision : '';
    const attachment = repository && revision
      ? (target: string) => wikiAttachmentHref(repository, target, revision) : undefined;
    return (href: string) => wikiMarkdownLink(href, file, (target) => wikiLink(target, route)) ??
      (attachment ? wikiAttachmentLink(href, file, attachment) : null);
  });

  $effect(() => {
    const who = context;
    const abort = new AbortController();
    home = undefined;
    id = '';
    markdown = '';
    editingRevision = '';
    creatingPage = false;
    newPage = '';
    error = '';
    notice = '';
    saving = false;
    showingHistory = false;
    loading = true;
    requestSequence += 1;
    if (authState.status !== 'loading' && owner && slug) {
      void workspace.repository(owner, slug).then(async (repo) => {
        if (abort.signal.aborted || context !== who) return;
        id = repo.id;
        await refresh(id, abort.signal);
      }).catch((cause) => {
        if (abort.signal.aborted || who !== context) return;
        error = cause instanceof Error ? cause.message : 'Could not open the repository wiki.';
        loading = false;
      });
    }
    return () => abort.abort();
  });

  const cannotReadWiki = (cause: unknown) => isRequestAccessDenied(cause) ||
    (cause instanceof RequestStatusError && cause.status === 404);

  async function refresh(repo: string, signal?: AbortSignal, quiet = false) {
    const seq = ++requestSequence;
    if (!quiet) {
      error = '';
      loading = !home;
    }
    try {
      const result = await getWikiPage(repo, selected, signal);
      if (id === repo && !signal?.aborted && seq === requestSequence) {
        home = result;
        if (quiet && !editingRevision) error = '';
      }
    } catch (cause) {
      if (id === repo && !signal?.aborted && seq === requestSequence && (!quiet || cannotReadWiki(cause))) {
        home = undefined;
        error = cause instanceof Error ? cause.message : 'Could not refresh the wiki page.';
      }
    } finally {
      if (id === repo && !signal?.aborted && seq === requestSequence) loading = false;
    }
  }

  $effect(() => {
    const repo = id;
    const who = context;
    if (!repo || !wikiIsOpen || saving) return;
    const controller = new AbortController();
    let pending = false;
    async function check() {
      if (pending || document.hidden || controller.signal.aborted) return;
      pending = true;
      const sequence = requestSequence;
      const applies = () => !controller.signal.aborted && context === who && id === repo && sequence === requestSequence;
      try {
        const latest = await getWikiRevision(repo, controller.signal);
        if (!applies() || home?.state !== 'active') return;
        if (latest.state !== 'active' || latest.revision !== home.revision) {
          await refresh(repo, controller.signal, true);
        } else if (home.can_edit !== latest.can_edit || home.can_manage !== latest.can_manage || home.lore_url !== latest.lore_url) {
          home = { ...home, ...latest };
        }
      } catch (cause) {
        if (applies() && cannotReadWiki(cause)) {
          home = undefined;
          discardEdit();
          error = cause instanceof Error ? cause.message : 'This wiki is no longer accessible.';
        }
      } finally {
        pending = false;
      }
    }
    const wake = () => { void check(); };
    const timer = window.setInterval(wake, refreshInterval);
    document.addEventListener('visibilitychange', wake);
    return () => {
      controller.abort();
      window.clearInterval(timer);
      document.removeEventListener('visibilitychange', wake);
    };
  });

  async function changeWikiAccess(enabled: boolean) {
    if (saving || !id || !home?.can_manage) return;
    const repo = id;
    const who = context;
    error = '';
    notice = '';
    saving = true;
    try {
      await setWikiEnabled(repo, enabled);
      if (context !== who) return;
      await refresh(repo);
      if (context === who && !error) notice = enabled ? 'Wiki enabled.' : 'Wiki disabled. Its native repository was kept.';
    } catch (cause) {
      if (context === who) error = cause instanceof Error ? cause.message : 'Could not change wiki access.';
    } finally {
      if (context === who) saving = false;
    }
  }

  async function openEditor(create: boolean) {
    if (!home?.can_edit || home.state !== 'active' || saving) return;
    const who = context;
    creatingPage = create;
    newPage = '';
    markdown = create ? '' : home.markdown;
    editingRevision = home.revision;
    error = '';
    notice = '';
    await tick();
    if (context !== who || !editingRevision) return;
    if (create) pathField?.focus();
    else await composer?.focus();
  }

  function discardEdit() {
    if (saving) return;
    markdown = '';
    editingRevision = '';
    creatingPage = false;
    newPage = '';
    error = '';
  }

  async function cancelEditing() {
    if (saving) return;
    const who = context;
    const create = creatingPage;
    discardEdit();
    await tick();
    if (context === who && !editingRevision) (create ? newPageButton : editButton)?.focus();
  }

  async function save(event: SubmitEvent) {
    event.preventDefault();
    const expected = editingRevision;
    if (saving || !id || !markdown.trim() ||
      (expected ? !home?.can_edit || draftIsStale : !home?.can_create)) return;
    const create = creatingPage;
    const target = create ? newPage : selected;
    if (create && !newPageValid) {
      error = 'Enter an unused Markdown path such as Guides/Build.md.';
      return;
    }
    if (new TextEncoder().encode(markdown).length > 256 * 1024) {
      error = 'Your wiki page must be at most 256 KiB.';
      return;
    }
    const repo = id;
    const who = context;
    saving = true;
    error = '';
    try {
      if (expected) await updateWikiPage(repo, target, markdown, expected, create);
      else await createWikiHome(repo, markdown);
      if (context !== who) return;
      markdown = '';
      editingRevision = '';
      creatingPage = false;
      newPage = '';
      if (create) {
        await goto(wikiLink(target));
        return;
      }
      await refresh(repo);
      if (context === who && home?.state === 'active') notice = expected ? (selected === 'Home.md' ? 'Wiki home updated.' : 'Wiki page updated.') : 'Wiki home published.';
    } catch (cause) {
      if (context === who) error = cause instanceof Error ? cause.message : 'Could not save the wiki page.';
    } finally {
      if (context === who) saving = false;
    }
  }
  function loadHistory(signal: AbortSignal) {
    return getWikiHistory(id, selected, signal);
  }

</script>

<svelte:head><title>Wiki · {slug} · SourceLab</title></svelte:head>

<section class="wiki" aria-labelledby="wiki-heading">
  <header>
    <h1 id="wiki-heading">Wiki</h1>
    <p>Documentation in this repository’s native Lore wiki.</p>
  </header>
  {#if !editingRevision && (home?.state === 'active' || selected !== 'Home.md')}
    <WikiPageNavigation pages={home?.pages ?? []} {selected} href={wikiLink} limited={home?.index_limited ?? false} />
  {/if}
  {#if notice}<p role="status">{notice}</p>{/if}
  {#if error}<p role="alert">{error}</p>{/if}
  {#if loading}
    <p role="status">Loading wiki…</p>
  {:else if home?.state === 'active'}
    <SettingsPanel heading="wiki-home-heading" title={pageTitle}>
      {#if editingRevision}
        <form onsubmit={save}>
          {#if creatingPage}
            <label>Page path <input bind:this={pathField} bind:value={newPage} placeholder="Guides/Build.md" maxlength="240" required spellcheck={false} disabled={saving} /></label>
            <p>Use a relative path ending in .md. Folders are created as needed.</p>
          {/if}
          <MarkdownComposer bind:this={composer} bind:value={markdown} label={creatingPage ? 'New page Markdown' : `${pageTitle} page Markdown`} disabled={saving} {relativeLink} />
          {#if draftIsStale}
            <p role="status">A newer revision is available. Review it before applying your draft.</p>
            <details>
              <summary>Review the latest {pageTitle} page</summary>
              <MarkdownView source={home.markdown} {relativeLink} />
              {#if home.can_edit}
                <button type="button" disabled={saving} onclick={() => { if (home?.can_edit) editingRevision = home.revision; }}>
                  Keep draft against this revision
                </button>
              {/if}
            </details>
          {/if}
          <div class="wiki-actions">
            <button type="submit" disabled={saving || draftIsStale || !home.can_edit || !markdown.trim() || (creatingPage && !newPageValid)}>{saving ? 'Saving…' : creatingPage ? 'Create page' : 'Save changes'}</button>
            <button type="button" disabled={saving} onclick={cancelEditing}>{creatingPage ? 'Cancel new page' : 'Cancel editing'}</button>
          </div>
        </form>
      {:else}
        <MarkdownView source={home.markdown} {relativeLink} />
      {/if}
      <div class="wiki-actions">
        <span title={home.revision}>Revision <code>{home.revision.slice(0, 12)}</code></span>
        <button type="button" disabled={saving} onclick={() => refresh(id)}>Refresh wiki</button>
        {#if home.can_edit && !editingRevision}
          <button type="button" bind:this={editButton} disabled={saving} onclick={() => openEditor(false)}>Edit {pageTitle}</button>
          <button type="button" bind:this={newPageButton} disabled={saving} onclick={() => openEditor(true)}>New page</button>
        {/if}
        {#if home.can_manage && !editingRevision}<button type="button" disabled={saving} onclick={() => changeWikiAccess(false)}>Disable wiki</button>{/if}
      </div>
      {#if home.lore_url}
        <label>Native clone URL <input readonly value={home.lore_url} spellcheck={false} /></label>
      {/if}
    </SettingsPanel>
    {#if !editingRevision}
      <div class="wiki-actions">
        <button type="button" disabled={saving} aria-expanded={showingHistory}
          onclick={() => { showingHistory = !showingHistory; }}>History</button>
      </div>
      {#if showingHistory}
        {#key home.revision}
          <WikiHistoryPanel revision={home.revision} load={loadHistory} />
        {/key}
      {/if}
    {/if}
  {:else if home?.can_create}
    <SettingsPanel heading="wiki-create-heading" title="Create the wiki home">
      {#if home.state === 'preparing'}
        <p>A previous attempt was interrupted. Retry with the same Markdown.</p>
      {/if}
      <form onsubmit={save}>
        <MarkdownComposer bind:value={markdown} label="Home page Markdown" disabled={saving} {relativeLink} />
        <button type="submit" disabled={saving || !markdown.trim()}>{saving ? 'Publishing…' : 'Publish wiki home'}</button>
      </form>
    </SettingsPanel>
  {:else if home?.state === 'disabled'}
    <p>This repository’s wiki is disabled. Its native data is preserved.</p>
    {#if home.can_manage}<button type="button" disabled={saving} onclick={() => changeWikiAccess(true)}>Enable wiki</button>{/if}
  {:else if home}
    <p>This repository doesn’t have a wiki yet.</p>
  {:else if id && error}
    <button type="button" onclick={() => refresh(id)}>Try again</button>
  {/if}
</section>

<style>
  .wiki { display: grid; gap: var(--space-4); min-width: 0; margin-inline: auto; max-width: 72rem; padding: var(--space-4); }
  .wiki header p { color: var(--color-ink-2); }
  form, label { display: grid; gap: var(--space-2); min-width: 0; }
  .wiki-actions { display: flex; justify-content: space-between; align-items: center; flex-wrap: wrap; gap: var(--space-2); }
  button { justify-self: start; }
</style>
