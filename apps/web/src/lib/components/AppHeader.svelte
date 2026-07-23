<script lang="ts">
  // biome-ignore lint/correctness/noUnusedImports: Svelte template usage is not visible to Biome.
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  // biome-ignore lint/correctness/noUnusedImports: Svelte template usage is not visible to Biome.
  import { authState, initialiseAuth, signOut } from '$lib/auth.svelte';
  // biome-ignore lint/correctness/noUnusedImports: Svelte template usage is not visible to Biome.
  import BrandMark from './BrandMark.svelte';
  // biome-ignore lint/correctness/noUnusedImports: Svelte template usage is not visible to Biome.
  import Icon from './Icon.svelte';

  let menuOpen = $state(false);
  let showCreateMenu = $state(false);
  let menuButton: HTMLButtonElement;

  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  const links = [
    { label: 'Home', href: resolve('/') },
    { label: 'Explore', href: resolve('/explore') },
  ] as const;

  initialiseAuth();

  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  const isCurrent = (href: string): boolean => {
    const path = href.startsWith('/') ? href : new URL(href, 'http://localhost').pathname;
    return path === (page.url.pathname || '/');
  };

  const closeMenu = (returnFocus = false): void => {
    menuOpen = false;
    if (returnFocus) menuButton?.focus();
  };

  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  const handleSignOut = async (): Promise<void> => {
    await signOut();
    closeMenu();
  };

  // biome-ignore lint/correctness/noUnusedVariables: Svelte window action usage is not visible to Biome.
  const handleKeydown = (event: KeyboardEvent): void => {
    if (event.key === 'Escape' && menuOpen) {
      event.preventDefault();
      closeMenu(true);
    }
    if (event.key === 'Escape' && showCreateMenu) showCreateMenu = false;
  };
</script>

<svelte:window onkeydown={handleKeydown} />

<header class="app-header">
  <div class="app-header__inner">
    <BrandMark />
    <nav id="primary-navigation" class:app-header__nav--open={menuOpen} class="app-header__nav" aria-label="Primary navigation">
      {#each links as link}
        <a
          href={link.href}
          aria-current={isCurrent(link.href) ? 'page' : undefined}
          onclick={() => closeMenu()}
        >{link.label}</a>
      {/each}
      <div class="nav-auth">
        {#if authState.isAuthenticated}
          <span class="auth-username" aria-label="Signed in as {authState.user?.username}">
            {authState.user?.username}
          </span>
          <button
            class="sign-out"
            type="button"
            onclick={handleSignOut}
          >Sign out</button>
        {:else if authState.status === 'anonymous'}
          <a class="auth-link" href={resolve('/sign-in')} onclick={() => closeMenu()}>Sign in</a>
          <a class="auth-link auth-link--primary" href={resolve('/register')} onclick={() => closeMenu()}>Register</a>
        {/if}
      </div>
    </nav>
    <div class="app-header__actions">
      {#if authState.isAuthenticated}
        <div class="create-dropdown">
          <button
            class="create-button"
            type="button"
            aria-expanded={showCreateMenu}
            aria-haspopup="menu"
            onclick={() => (showCreateMenu = !showCreateMenu)}
          >
            <Icon name="plus" />
            <span>Create</span>
          </button>
          {#if showCreateMenu}
            <div class="create-menu" role="menu">
              <button
                type="button"
                role="menuitem"
                onclick={() => {
                  showCreateMenu = false;
                  goto('/repositories/new');
                }}
              ><Icon name="folder" /> New repository</button>
            </div>
          {/if}
        </div>
      {/if}
      {#if authState.isAuthenticated}
        <span class="auth-username auth-username--desktop" aria-label="Signed in as {authState.user?.username}">
          {authState.user?.username}
        </span>
        <button
          class="sign-out sign-out--desktop"
          type="button"
          onclick={handleSignOut}
        >Sign out</button>
      {:else if authState.status === 'anonymous'}
        <a class="auth-link auth-link--desktop" href={resolve('/sign-in')}>Sign in</a>
        <a class="auth-link auth-link--primary auth-link--desktop" href={resolve('/register')}>Register</a>
      {/if}
      <button
        bind:this={menuButton}
        class="menu-button"
        type="button"
        aria-expanded={menuOpen}
        aria-controls="primary-navigation"
        aria-label={menuOpen ? 'Close menu' : 'Open menu'}
        onclick={() => (menuOpen = !menuOpen)}
      >
        {#if menuOpen}
          <Icon name="close" />
        {:else}
          <span class="menu-glyph" aria-hidden="true"><i></i><i></i><i></i></span>
        {/if}
      </button>
    </div>
  </div>
</header>

<style>
  .app-header {
    border-bottom: 1px solid var(--color-line-1);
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

  .app-header__nav {
    display: flex;
    align-items: center;
    gap: var(--space-1);
    margin-left: auto;
  }

  .nav-auth { display: none; }

  .app-header__nav a,
  .auth-link,
  .sign-out,
  .menu-button {
    min-height: 40px;
    padding: var(--space-2) var(--space-3);
    border: 1px solid transparent;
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
  }

  .create-dropdown { position: relative; }
  .create-button { display: flex; align-items: center; gap: var(--space-2); min-height: 40px; padding: var(--space-2) var(--space-3); border: 1px solid var(--color-line-1); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-1); font: 500 var(--type-body) var(--font-ui); cursor: pointer; }
  .create-button:hover { border-color: var(--color-signal-1); }
  .create-menu { position: absolute; top: calc(100% + var(--space-2)); right: 0; z-index: var(--z-popover); min-width: 200px; padding: var(--space-2); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-3); }
  .create-menu button { display: flex; align-items: center; gap: var(--space-2); width: 100%; min-height: 40px; padding: var(--space-2) var(--space-3); border: 0; border-radius: var(--radius-control); color: var(--color-ink-1); background: transparent; text-align: left; font: var(--type-body) var(--font-ui); cursor: pointer; }
  .create-menu button:hover { background: var(--color-surface-selected); }

  .auth-username {
    color: var(--color-ink-3);
    font: var(--type-caption) var(--font-ui);
  }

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

  .sign-out {
    cursor: pointer;
  }

  .sign-out:hover {
    color: var(--color-status-error);
    background: var(--color-surface-selected);
  }

  .menu-button { display: none; cursor: pointer; }
  .menu-glyph { display: grid; gap: 3px; width: 18px; }
  .menu-glyph i { display: block; height: 2px; border-radius: var(--radius-pill); background: currentColor; }

  @media (max-width: 900px) {
    .app-header__inner { position: relative; min-height: 64px; }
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
      border: 1px solid var(--color-line-1);
      background: var(--color-surface-3);
    }
    .app-header__nav a { justify-content: flex-start; width: 100%; }
    .nav-auth { display: grid; gap: var(--space-1); padding-top: var(--space-2); border-top: 1px solid var(--color-line-1); }
    .nav-auth .auth-link, .nav-auth .sign-out { justify-content: flex-start; width: 100%; }
    .auth-link--desktop, .sign-out--desktop, .auth-username--desktop { display: none; }
  }

  @media (max-width: 640px) {
    .app-header__inner { width: calc(100% - var(--space-6) * 2); }
    .create-button span { display: none; }
    .create-button { padding: var(--space-2); }
  }
</style>
