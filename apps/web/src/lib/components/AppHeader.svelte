<script lang="ts">
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  import { onMount, tick } from 'svelte';
  import { fetchOwnedTeams, type Team } from '$lib/api/teams';
  import WorkIcon from '$lib/dashboard/WorkIcon.svelte';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import { instanceInfo, refreshInstanceInfo } from '$lib/instance-info.svelte';
  import GuestColorScheme from './GuestColorScheme.svelte';
  import BrandMark from './BrandMark.svelte';
  import { HeaderMenu } from './header-menu.svelte';
  import Icon from './Icon.svelte';
  import TeamChooser from './TeamChooser.svelte';
  import UserMenu from './UserMenu.svelte';

  let menuOpen = $state(false);
  let compactNavigation = $state(false);
  let navigation: HTMLElement;
  const create = new HeaderMenu();
  let searchTerm = $state('');
  let searchOpen = $state(false);
  let searchTrigger = $state<HTMLButtonElement>();
  let searchPanel = $state<HTMLDivElement>();
  let searchInput = $state<HTMLInputElement>();
  let menuButton: HTMLButtonElement;
  let ownedTeams = $state<Team[]>([]);
  let chooser = $state<{ actor: string; choices: Team[] }>();

  const links = [
    { label: 'Home', href: resolve('/') },
    { label: 'Explore', href: resolve('/explore') },
  ] as const;

  initialiseAuth();
  onMount(() => {
    void refreshInstanceInfo();
    if (typeof window.matchMedia !== 'function') return;
    const mobileSearch = window.matchMedia('(max-width: 640px)');
    const mobileNav = window.matchMedia('(max-width: 900px)');
    const resetSearch = (): void => { searchOpen = false; };
    const resetNav = (): void => {
      compactNavigation = mobileNav.matches;
      menuOpen = false;
    };
    resetNav();
    mobileSearch.addEventListener('change', resetSearch);
    mobileNav.addEventListener('change', resetNav);
    return () => {
      mobileSearch.removeEventListener('change', resetSearch);
      mobileNav.removeEventListener('change', resetNav);
    };
  });

  $effect(() => {
    if (!create.open || !authState.user?.id) return;
    const abort = new AbortController();
    void fetchOwnedTeams(abort.signal).then((teams) => {
      if (!abort.signal.aborted) ownedTeams = teams;
    }).catch(() => {
      // Fail closed without a verified owner roster.
    });
    return () => { abort.abort(); ownedTeams = []; };
  });

  function openAccessGroupComposer(id: string) {
    const query = new URLSearchParams({ view: 'team', id, 'access-group': 'new' });
    void goto(`${resolve('/dashboard/directory')}?${query}`);
  }

  function createAccessGroup() {
    const choices = [...ownedTeams];
    const actor = authState.user?.id;
    if (!actor || choices.length === 0) return;
    create.close();
    if (choices.length === 1 && choices[0]) openAccessGroupComposer(choices[0].id);
    else chooser = { actor, choices };
  }

  const isCurrent = (href: string): boolean => {
    const path = href.startsWith('/') ? href : new URL(href, 'http://localhost').pathname;
    return path === (page.url.pathname || '/');
  };

  const closeMenu = (returnFocus = false): void => {
    menuOpen = false;
    if (returnFocus) menuButton?.focus({ preventScroll: true });
  };

  const closeSearch = (returnFocus = false): void => {
    searchOpen = false;
    if (returnFocus) searchTrigger?.focus({ preventScroll: true });
  };

  async function toggleSearch(): Promise<void> {
    if (searchOpen) {
      closeSearch(true);
      return;
    }
    closeMenu();
    create.close();
    searchOpen = true;
    await tick();
    if (searchOpen) searchInput?.focus({ preventScroll: true });
  }

  const handleSearch = (event: SubmitEvent): void => {
    event.preventDefault();
    const term = searchTerm.trim();
    closeMenu();
    closeSearch();
    goto(term === '' ? '/search' : `/search?q=${encodeURIComponent(term)}`);
  };

  const closeOutside = (event: PointerEvent | FocusEvent): void => {
    if (!(event.target instanceof Node)) return;
    if (menuOpen && !menuButton.contains(event.target) && !navigation?.contains(event.target)) closeMenu();
    if (searchOpen && !searchTrigger?.contains(event.target) && !searchPanel?.contains(event.target)) closeSearch();
  };

  const handleKeydown = (event: KeyboardEvent): void => {
    if (event.key !== 'Escape' || event.defaultPrevented) return;
    if (searchOpen) {
      event.preventDefault();
      closeSearch(true);
      return;
    }
    if (menuOpen) {
      event.preventDefault();
      closeMenu(true);
    }
  };
</script>

<svelte:window onkeydown={handleKeydown} onpointerdown={closeOutside} onfocusin={closeOutside} />

{#snippet primaryNavigation()}
  <nav bind:this={navigation} id="primary-navigation" class:app-header__nav--open={menuOpen} class:overlay-glass={menuOpen} class="app-header__nav" aria-label="Primary navigation">
    {#each links as link}
      <a
        href={link.href}
        aria-current={isCurrent(link.href) ? 'page' : undefined}
        onclick={() => closeMenu()}
      >{link.label}</a>
    {/each}
    {#if authState.isAuthenticated}
      <a class="nav-reviews" href="/dashboard?view=pulls&pulls=review_requested" onclick={() => closeMenu()}>
        <WorkIcon kind="pull" /> Review requests
      </a>
    {:else if authState.status === 'anonymous'}
      <div class="nav-auth">
        <a class="auth-link" href={resolve('/sign-in')} onclick={() => closeMenu()}>Sign in</a>
        {#if instanceInfo.canStartRegistration}
          <a class="auth-link auth-link--primary" href={resolve('/register')} onclick={() => closeMenu()}>Register</a>
        {/if}
      </div>
    {/if}
  </nav>
{/snippet}

<header class="app-header" class:workspace={authState.isAuthenticated}>
  <div class="app-header__inner">
    <BrandMark label={instanceInfo.name} iconURL={instanceInfo.iconURL} href={authState.isAuthenticated ? resolve('/dashboard') : resolve('/')} />
    {#if !compactNavigation}{@render primaryNavigation()}{/if}
    <div class="app-header__actions">
      <button type="button" class="header-search-trigger" bind:this={searchTrigger}
        aria-label="Repository search" aria-controls="header-search-panel" aria-expanded={searchOpen}
        onclick={() => void toggleSearch()}>
        <Icon name="search" /><span>Search</span>
      </button>
      <div class="header-search-panel" class:search-open={searchOpen} class:overlay-glass={searchOpen}
        id="header-search-panel" bind:this={searchPanel}>
        <!-- biome-ignore lint/a11y/useSemanticElements: <form role="search"> is a valid search landmark; wrapping it in <search> would only duplicate the landmark. -->
        <form class="header-search" role="search" onsubmit={handleSearch}>
          <label class="sr-only" for="header-search-input">Search repositories</label>
          <input
            bind:this={searchInput}
            id="header-search-input"
            name="q"
            type="search"
            bind:value={searchTerm}
            maxlength="100"
            placeholder="Find a repository"
            autocomplete="off"
          />
          <button type="submit" aria-label="Search repositories">
            <Icon name="search" />
          </button>
        </form>
      </div>
      {#if authState.isAuthenticated}
        <div class="create-dropdown">
          <button
            bind:this={create.trigger}
            class="create-button"
            type="button"
            aria-expanded={create.open}
            aria-controls="header-create-menu"
            aria-haspopup="menu"
            aria-label="Create"
            onclick={create.toggle}
            onkeydown={create.triggerKeydown}
          >
            <Icon name="plus" />
            <span>Create</span>
          </button>
          {#if create.open}
            <div class="create-menu overlay-glass" id="header-create-menu" role="menu" aria-label="Create"
              bind:this={create.panel} onkeydown={create.menuKeydown} tabindex="-1">
              {#if instanceInfo.canCreateRepository}<button
                type="button"
                role="menuitem" tabindex="-1"
                onclick={() => {
                  create.close();
                  goto('/repositories/new');
                }}
              ><Icon name="folder" /> New repository</button>{/if}
              <button type="button" role="menuitem" tabindex="-1" onclick={() => {
                create.close();
                void goto(resolve('/dashboard/pulls/new'));
              }}><WorkIcon kind="pull" /> New pull request</button>
              {#if ownedTeams.length && instanceInfo.canCreateAccessGroup}
                <button type="button" role="menuitem" tabindex="-1" onclick={createAccessGroup}><WorkIcon kind="teams" /> New access group</button>
              {/if}
            </div>
          {/if}
        </div>
      {/if}
      {#if authState.isAuthenticated}
        <a class="work-reviews" href="/dashboard?view=pulls&pulls=review_requested" aria-label="Review requests" title="Review requests">
          <WorkIcon kind="pull" />
        </a>
        <UserMenu />
      {:else if authState.status === 'anonymous'}
        <GuestColorScheme />
        <a class="auth-link auth-link--desktop" href={resolve('/sign-in')}>Sign in</a>
        {#if instanceInfo.canStartRegistration}
          <a class="auth-link auth-link--primary auth-link--desktop" href={resolve('/register')}>Register</a>
        {/if}
      {/if}
      <button
        bind:this={menuButton}
        class="menu-button"
        type="button"
        aria-expanded={menuOpen}
        aria-controls="primary-navigation"
        aria-label={menuOpen ? 'Close menu' : 'Open menu'}
        onclick={() => { closeSearch(); create.close(); menuOpen = !menuOpen; }}
      >
        {#if menuOpen}
          <Icon name="close" />
        {:else}
          <span class="menu-glyph" aria-hidden="true"><i></i><i></i><i></i></span>
        {/if}
      </button>
    </div>
    <!-- In the collapsed layout, Tab from the disclosure must reach its links first. -->
    {#if compactNavigation}{@render primaryNavigation()}{/if}
  </div>
</header>

{#if chooser && chooser.actor === authState.user?.id}
  <TeamChooser teams={chooser.choices}
    title="Choose a team" description="Create the access group in a team you own."
    onchoose={(id) => { chooser = undefined; openAccessGroupComposer(id); }}
    oncancel={() => { chooser = undefined; create.trigger?.focus(); }} />
{/if}

<style>
  .app-header {
    position: relative;
    z-index: var(--z-header);
    border-bottom: var(--border-width) solid var(--color-line-1);
  }

  .app-header__inner {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-6);
    width: min(var(--layout-forge), calc(100% - var(--space-6) * 2));
    min-height: 72px;
    margin: 0 auto;
  }

  .workspace .app-header__inner { width: calc(100% - var(--space-6) * 2); }

  .app-header__nav {
    display: flex;
    align-items: center;
    gap: var(--space-1);
    margin-right: auto;
  }

  .nav-auth { display: none; }
  .app-header__nav a.nav-reviews { display: none; }
  .work-reviews { display: grid; place-items: center; width: 38px; min-height: 40px; padding: var(--space-1); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-1); color: var(--color-ink-2); text-decoration: none; }
  .work-reviews:hover { border-color: var(--color-signal-1); color: var(--color-signal-1); }

  .app-header__nav a,
  .auth-link,
  .menu-button {
    min-height: 40px;
    padding: var(--space-2) var(--space-3);
    border: var(--border-width) solid transparent;
    border-radius: var(--radius-control);
    color: var(--color-ink-2);
    background: transparent;
    font: 500 var(--type-body) var(--font-ui);
    text-decoration: none;
  }

  .app-header__nav a {
    display: inline-flex;
    align-items: center;
    gap: var(--space-1);
  }

  .app-header__nav a:hover,
  .app-header__nav a[aria-current='page'] {
    color: var(--color-signal-1);
    background: var(--color-surface-selected);
  }

  .app-header__actions {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    /* The brand can ellipsize; keep every action and the search field usable. */
    flex: none;
  }

  .header-search-panel { min-width: 0; }
  .header-search-trigger { display: none; }

  .header-search {
    min-width: 0;
    display: flex;
    align-items: center;
    gap: var(--space-1);
    min-height: 40px;
    padding: 0 var(--space-1) 0 var(--space-3);
    border: var(--border-width) solid var(--color-line-1);
    border-radius: var(--radius-control);
    background: var(--color-surface-1);
  }

  .header-search:focus-within { border-color: var(--color-signal-1); }

  .header-search input {
    width: 150px;
    min-width: 0;
    min-height: 36px;
    border: 0;
    color: var(--color-ink-1);
    background: transparent;
    font: var(--type-caption) var(--font-ui);
  }

  .header-search input:focus { outline: none; }

  .header-search button {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 32px;
    height: 32px;
    flex: none;
    border: 0;
    border-radius: var(--radius-control);
    color: var(--color-ink-2);
    background: transparent;
    cursor: pointer;
  }

  .header-search button:hover {
    color: var(--color-signal-1);
    background: var(--color-surface-selected);
  }

  .create-dropdown { position: relative; }
  .create-button { display: flex; align-items: center; gap: var(--space-2); min-height: 40px; padding: var(--space-2) var(--space-3); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-1); font: 500 var(--type-body) var(--font-ui); cursor: pointer; }
  .create-button:hover { border-color: var(--color-signal-1); }
  .create-menu { position: absolute; top: calc(100% + var(--space-2)); right: 0; z-index: var(--z-popover); width: min(14rem, calc(100vw - var(--space-6))); padding: var(--space-2); }
  .create-menu, .app-header__nav--open {
    max-block-size: calc(100dvh - 5.5rem);
    overflow: auto;
    overscroll-behavior: contain;
  }
  .create-menu button { display: flex; align-items: center; gap: var(--space-2); width: 100%; min-height: 40px; padding: var(--space-2) var(--space-3); border: 0; border-radius: var(--radius-control); color: var(--color-ink-1); background: transparent; text-align: left; font: var(--type-body) var(--font-ui); cursor: pointer; }
  .create-menu button:hover,
  .create-menu button:focus-visible { color: var(--color-signal-1); background: var(--color-surface-selected); }

  .auth-link {
    cursor: pointer;
  }

  .auth-link:hover {
    color: var(--color-signal-1);
    background: var(--color-surface-selected);
  }

  .auth-link--primary {
    border-color: var(--color-signal-1);
    color: var(--color-signal-1);
  }

  .auth-link--primary:hover {
    color: var(--color-canvas);
    background: var(--color-signal-1);
  }

  .menu-button { display: none; cursor: pointer; }
  .menu-glyph { display: grid; gap: 3px; width: 18px; }
  .menu-glyph i { display: block; height: 2px; border-radius: var(--radius-pill); background: currentColor; }

  @media (min-width: 901px) {
    .app-header__nav.overlay-glass {
      border: 0;
      background: none;
      box-shadow: none;
      -webkit-backdrop-filter: none;
      backdrop-filter: none;
    }
  }

  @media (max-width: 900px) {
    .app-header__inner { position: relative; min-height: 64px; }
    .header-search input { width: 130px; }
    .menu-button { display: inline-flex; align-items: center; justify-content: center; font-size: 20px; }
    .app-header__nav { display: none; }
    .app-header__nav.app-header__nav--open {
      position: absolute;
      z-index: var(--z-popover, 20);
      top: calc(100% + 1px);
      right: 0;
      left: 0;
      display: grid;
      gap: var(--space-1);
      padding: var(--space-2);
      margin-left: 0;
    }
    .app-header__nav a { justify-content: flex-start; width: 100%; }
    .app-header__nav a.nav-reviews { display: inline-flex; }
    .work-reviews { display: none; }
    .nav-auth { display: grid; gap: var(--space-1); padding-top: var(--space-2); border-top: var(--border-width) solid var(--color-line-1); }
    .nav-auth .auth-link { justify-content: flex-start; width: 100%; }
    .auth-link--desktop { display: none; }
  }

  @media (max-width: 640px) {
    .app-header__inner, .workspace .app-header__inner { width: calc(100% - var(--space-3) * 2); gap: var(--space-2); }
    .app-header__actions { gap: var(--space-1); }
    .header-search-trigger {
      display: inline-flex; align-items: center; justify-content: center; gap: var(--space-1);
      min-height: 40px; min-width: 40px; flex: none; padding: var(--space-1) var(--space-2);
      border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control);
      font: 500 var(--type-body) var(--font-ui); color: var(--color-ink-2);
      background: var(--color-surface-1); cursor: pointer;
    }
    .header-search-trigger:hover, .header-search-trigger[aria-expanded='true'] {
      border-color: var(--color-signal-1); color: var(--color-signal-1);
    }
    .header-search-panel { display: none; }
    .header-search-panel.search-open {
      position: absolute; inset-inline: 0; top: calc(100% + var(--space-1));
      z-index: var(--z-popover); display: block; padding: var(--space-2);
    }
    .header-search { gap: var(--space-1); padding: 0 var(--space-1) 0 var(--space-2); }
    .header-search input { flex: 1; width: 100%; font-size: 16px; }
    .header-search button { width: 36px; height: 36px; padding: 0; }
    .menu-button { padding-inline: var(--space-2); }
    .create-button, .menu-button { min-width: 40px; justify-content: center; }
    .create-dropdown { position: static; }
    .create-menu { top: calc(100% + var(--space-1)); }
    .create-button span { display: none; }
    .create-button { padding: var(--space-2); }
  }

  @media (max-width: 440px) {
    .workspace .header-search-trigger span { display: none; }
    .workspace .app-header__actions { margin-left: auto; }
  }
  @media (max-width: 360px) {
    .header-search-trigger span { display: none; }
  }

  .sr-only {
    position: absolute;
    width: 1px;
    height: 1px;
    padding: 0;
    margin: -1px;
    overflow: hidden;
    clip: rect(0, 0, 0, 0);
    white-space: nowrap;
    border: 0;
  }

  .app-header { background: var(--color-canvas); }
  .app-header__inner { gap: clamp(12px, 3vw, 52px); }
  .app-header__nav a[aria-current='page'] { background: transparent; color: var(--color-ink-1); font-weight: 700; }
  .app-header__nav a[aria-current='page']::before { content: ''; width: 6px; height: 6px; border-radius: 50%; background: var(--brand); }
  .auth-link--primary { background: var(--color-ink-1); color: var(--color-canvas); border-color: transparent; }
  .header-search { background: var(--color-surface-1); border-color: var(--color-line-2); }
  .header-search button { order: -1; }
  @media (min-width: 901px) {
    .app-header__inner { min-height: 76px; }
    .workspace .app-header__inner { min-height: 62px; }
  }
</style>
