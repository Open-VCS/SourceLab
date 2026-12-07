<script lang="ts">
  // biome-ignore lint/correctness/noUnusedImports: Svelte template usage is not visible to Biome.
  import { resolve } from '$app/paths';
  import { tick } from 'svelte';
  import { authState, signOut } from '$lib/auth.svelte';
  // biome-ignore lint/correctness/noUnusedImports: Svelte template usage is not visible to Biome.
  import Icon from './Icon.svelte';

  let { onopen }: { onopen?: () => void } = $props();

  let open = $state(false);
  let root = $state<HTMLDivElement>();
  let trigger = $state<HTMLButtonElement>();
  let menu = $state<HTMLDivElement>();

  const username = $derived(authState.user?.username ?? '');
  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  const email = $derived(authState.user?.email ?? '');
  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  const initial = $derived(username.slice(0, 1).toUpperCase() || '?');

  const menuItems = (): HTMLElement[] =>
    menu
      ? Array.from(menu.querySelectorAll<HTMLElement>('[role="menuitem"]'))
      : [];

  const focusItem = (index: number): void => {
    const items = menuItems();
    if (items.length === 0) return;
    const bounded = ((index % items.length) + items.length) % items.length;
    items[bounded]?.focus();
  };

  const openMenu = async (focus: 'first' | 'last' | 'none' = 'first'): Promise<void> => {
    if (open) return;
    onopen?.();
    open = true;
    await tick();
    if (focus === 'first') focusItem(0);
    else if (focus === 'last') focusItem(menuItems().length - 1);
  };

  const closeMenu = (returnFocus = false): void => {
    open = false;
    if (returnFocus) trigger?.focus();
  };

  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  const toggle = async (): Promise<void> => {
    if (open) closeMenu();
    else await openMenu();
  };

  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  const handleWindowClick = (event: MouseEvent): void => {
    if (!open) return;
    const target = event.target;
    if (target instanceof Node && root?.contains(target)) return;
    closeMenu();
  };

  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  const handleWindowKeydown = (event: KeyboardEvent): void => {
    if (!open) return;
    if (event.key === 'Escape') {
      event.preventDefault();
      closeMenu(true);
    }
  };

  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  const handleTriggerKeydown = (event: KeyboardEvent): void => {
    if (event.key === 'ArrowDown') {
      event.preventDefault();
      void openMenu('first');
    } else if (event.key === 'ArrowUp') {
      event.preventDefault();
      void openMenu('last');
    }
  };

  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  const handleMenuKeydown = (event: KeyboardEvent): void => {
    const items = menuItems();
    const current = document.activeElement;
    const index = current instanceof HTMLElement ? items.indexOf(current) : -1;

    switch (event.key) {
      case 'ArrowDown':
        event.preventDefault();
        focusItem(index + 1);
        break;
      case 'ArrowUp':
        event.preventDefault();
        focusItem(index - 1);
        break;
      case 'Home':
        event.preventDefault();
        focusItem(0);
        break;
      case 'End':
        event.preventDefault();
        focusItem(items.length - 1);
        break;
      case 'Tab':
        event.preventDefault();
        closeMenu(true);
        break;
    }
  };

  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  const handleSignOut = async (): Promise<void> => {
    closeMenu();
    await signOut();
  };
</script>

<svelte:window onclick={handleWindowClick} onkeydown={handleWindowKeydown} />

<div class="user-menu" bind:this={root}>
  <button
    bind:this={trigger}
    id="user-menu-trigger"
    class="user-menu__trigger"
    class:user-menu__trigger--open={open}
    type="button"
    aria-haspopup="menu"
    aria-expanded={open}
    aria-controls="user-menu"
    aria-label="Account menu for {username}"
    onclick={() => void toggle()}
    onkeydown={handleTriggerKeydown}
  >
    <span class="user-menu__avatar" aria-hidden="true">{initial}</span>
    <span class="user-menu__name">{username}</span>
    <span class="user-menu__chevron" aria-hidden="true">
      <Icon name="chevron-down" />
    </span>
  </button>

  {#if open}
    <div
      bind:this={menu}
      id="user-menu"
      class="user-menu__panel"
      role="menu"
      tabindex="-1"
      aria-labelledby="user-menu-trigger"
      onkeydown={handleMenuKeydown}
    >
      <div class="user-menu__identity" role="presentation">
        <span class="user-menu__identity-name">{username}</span>
        {#if email}
          <span class="user-menu__identity-email">{email}</span>
        {/if}
      </div>

      <a
        class="user-menu__item"
        role="menuitem"
        tabindex="-1"
        href={resolve('/dashboard')}
        onclick={() => closeMenu()}
      >Profile</a>

      <a
        class="user-menu__item"
        role="menuitem"
        tabindex="-1"
        href={resolve('/@me/preferences')}
        onclick={() => closeMenu()}
      >Settings</a>

      {#if authState.isAdmin}
        <a
          class="user-menu__item"
          role="menuitem"
          tabindex="-1"
          href={resolve('/@me/preferences')}
          onclick={() => closeMenu()}
        >Server settings</a>
      {/if}

      <div class="user-menu__divider" role="separator"></div>

      <button
        class="user-menu__item user-menu__item--danger"
        role="menuitem"
        tabindex="-1"
        type="button"
        onclick={() => void handleSignOut()}
      >Log out</button>
    </div>
  {/if}
</div>

<style>
  .user-menu {
    position: relative;
  }

  .user-menu__trigger {
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
    min-height: 40px;
    max-width: 220px;
    padding: var(--space-1) var(--space-2) var(--space-1) var(--space-1);
    border: 1px solid transparent;
    border-radius: var(--radius-control);
    color: var(--color-ink-2);
    background: transparent;
    font: 500 var(--type-body) var(--font-ui);
    cursor: pointer;
  }

  .user-menu__trigger:hover,
  .user-menu__trigger--open {
    border-color: var(--color-line-1);
    color: var(--color-ink-1);
    background: var(--color-surface-selected);
  }

  .user-menu__trigger:focus-visible {
    outline: 2px solid var(--color-signal-1);
    outline-offset: 2px;
  }

  .user-menu__avatar {
    display: inline-flex;
    flex: none;
    align-items: center;
    justify-content: center;
    width: 28px;
    height: 28px;
    border-radius: var(--radius-pill);
    color: var(--color-canvas);
    background: var(--color-signal-1);
    font: 600 var(--type-caption) var(--font-ui);
  }

  .user-menu__name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .user-menu__chevron {
    display: inline-flex;
    flex: none;
    align-items: center;
    color: var(--color-ink-3);
    transition: transform 120ms ease;
  }

  .user-menu__trigger--open .user-menu__chevron {
    transform: rotate(180deg);
  }

  .user-menu__panel {
    position: absolute;
    top: calc(100% + var(--space-2));
    right: 0;
    z-index: var(--z-popover);
    min-width: 240px;
    padding: var(--space-2);
    border: 1px solid var(--color-line-1);
    border-radius: var(--radius-panel);
    background: var(--color-surface-3);
    box-shadow: 0 12px 32px rgba(0, 0, 0, 0.24);
  }

  .user-menu__identity {
    display: grid;
    gap: 2px;
    padding: var(--space-2) var(--space-3);
    margin-bottom: var(--space-1);
  }

  .user-menu__identity-name {
    overflow: hidden;
    color: var(--color-ink-1);
    font: 600 var(--type-body) var(--font-ui);
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .user-menu__identity-email {
    overflow: hidden;
    color: var(--color-ink-3);
    font: var(--type-caption) var(--font-ui);
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .user-menu__item {
    display: flex;
    align-items: center;
    width: 100%;
    min-height: 40px;
    padding: var(--space-2) var(--space-3);
    border: 0;
    border-radius: var(--radius-control);
    color: var(--color-ink-1);
    background: transparent;
    font: var(--type-body) var(--font-ui);
    text-align: left;
    text-decoration: none;
    cursor: pointer;
  }

  .user-menu__item:hover,
  .user-menu__item:focus-visible {
    color: var(--color-signal-1);
    background: var(--color-surface-selected);
    outline: none;
  }

  .user-menu__item--danger:hover,
  .user-menu__item--danger:focus-visible {
    color: var(--color-status-error);
  }

  .user-menu__divider {
    height: 1px;
    margin: var(--space-1) var(--space-2);
    background: var(--color-line-1);
  }

  @media (max-width: 640px) {
    .user-menu__name {
      display: none;
    }

    .user-menu__trigger {
      padding: var(--space-1);
    }
  }
</style>
