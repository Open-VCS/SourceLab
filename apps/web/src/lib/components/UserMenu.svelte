<script lang="ts">
  import { resolve } from '$app/paths';
  import { tick } from 'svelte';
  import { authState, signOut } from '$lib/auth.svelte';
  import Icon from './Icon.svelte';

  let { onopen }: { onopen?: () => void } = $props();

  let open = $state(false);
  let root = $state<HTMLDivElement>();
  let trigger = $state<HTMLButtonElement>();
  let menu = $state<HTMLDivElement>();

  const username = $derived(authState.user?.username ?? '');
  const email = $derived(authState.user?.email ?? '');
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

  const toggle = async (): Promise<void> => {
    if (open) closeMenu();
    else await openMenu();
  };

  const handleWindowClick = (event: MouseEvent): void => {
    if (!open) return;
    const target = event.target;
    if (target instanceof Node && root?.contains(target)) return;
    closeMenu();
  };

  const handleWindowKeydown = (event: KeyboardEvent): void => {
    if (!open) return;
    if (event.key === 'Escape') {
      event.preventDefault();
      closeMenu(true);
    }
  };

  const handleTriggerKeydown = (event: KeyboardEvent): void => {
    if (event.key === 'ArrowDown') {
      event.preventDefault();
      void openMenu('first');
    } else if (event.key === 'ArrowUp') {
      event.preventDefault();
      void openMenu('last');
    }
  };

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

      <hr class="user-menu__divider" />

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
    border: 1px solid rgba(255, 255, 255, 0.42);
    border-radius: var(--radius-panel);
    background:
      url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='160' height='160'%3E%3Cfilter id='n'%3E%3CfeTurbulence type='fractalNoise' baseFrequency='0.85' numOctaves='2' stitchTiles='stitch'/%3E%3C/filter%3E%3Crect width='160' height='160' filter='url(%23n)' opacity='0.05'/%3E%3C/svg%3E"),
      linear-gradient(160deg, rgba(255, 255, 255, 0.12) 0%, rgba(255, 255, 255, 0.07) 48%, rgba(255, 255, 255, 0.06) 100%),
      rgba(34, 46, 60, 0.29);
    -webkit-backdrop-filter: blur(40px) saturate(180%) brightness(1.12);
    backdrop-filter: blur(40px) saturate(180%) brightness(1.12);
    box-shadow:
      inset 0 1px 0 rgba(255, 255, 255, 0.5),
      inset 0 0 24px rgba(255, 255, 255, 0.05),
      0 18px 44px rgba(0, 0, 0, 0.42),
      0 2px 10px rgba(0, 0, 0, 0.24);
  }

  @supports not ((backdrop-filter: blur(1px)) or (-webkit-backdrop-filter: blur(1px))) {
    .user-menu__panel { background: var(--color-surface-3); }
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
    border: 0;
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
