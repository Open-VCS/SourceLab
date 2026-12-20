<script lang="ts">
  import { resolve } from '$app/paths';
  import { HeaderMenu } from './header-menu.svelte';
  import { authState, signOut } from '$lib/auth.svelte';
  import Icon from './Icon.svelte';

  const account = new HeaderMenu();

  const username = $derived(authState.user?.username ?? '');
  const email = $derived(authState.user?.email ?? '');
  const initial = $derived(username.slice(0, 1).toUpperCase() || '?');

  const handleSignOut = async (): Promise<void> => {
    account.close();
    await signOut();
  };
</script>

<div class="user-menu">
  <button
    bind:this={account.trigger}
    id="user-menu-trigger"
    class="user-menu__trigger"
    class:user-menu__trigger--open={account.open}
    type="button"
    aria-haspopup="menu"
    aria-expanded={account.open}
    aria-controls="user-menu"
    aria-label="Account menu for {username}"
    onclick={account.toggle}
    onkeydown={account.triggerKeydown}
  >
    <span class="user-menu__avatar" aria-hidden="true">{initial}</span>
    <span class="user-menu__name">{username}</span>
    <span class="user-menu__chevron" aria-hidden="true">
      <Icon name="chevron-down" />
    </span>
  </button>

  {#if account.open}
    <div
      bind:this={account.panel}
      id="user-menu"
      class="user-menu__panel overlay-glass"
      role="menu"
      tabindex="-1"
      aria-labelledby="user-menu-trigger"
      onkeydown={account.menuKeydown}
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
        href={resolve('/@me')}
        onclick={() => account.close()}
      >Profile</a>

      <a
        class="user-menu__item"
        role="menuitem"
        tabindex="-1"
        href={resolve('/@me/preferences')}
        onclick={() => account.close()}
      >Settings</a>

      {#if authState.isAdmin}
        <a
          class="user-menu__item"
          role="menuitem"
          tabindex="-1"
          href={resolve('/admin')}
          onclick={() => account.close()}
        >Administration</a>
        <a
          class="user-menu__item"
          role="menuitem"
          tabindex="-1"
          href={resolve('/admin/repository-reports')}
          onclick={() => account.close()}
        >Abuse reports</a>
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
    max-width: min(17vw, 220px);
    padding: var(--space-1) var(--space-2) var(--space-1) var(--space-1);
    border: var(--border-width) solid transparent;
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
    transition: transform var(--motion-fast) var(--ease-out);
  }

  .user-menu__trigger--open .user-menu__chevron {
    transform: rotate(180deg);
  }

  .user-menu__panel {
    position: absolute;
    top: calc(100% + var(--space-2));
    right: 0;
    z-index: var(--z-popover);
    inline-size: min(16rem, calc(100vw - var(--space-6)));
    max-block-size: min(28rem, calc(100dvh - 5.5rem));
    overflow: auto;
    overscroll-behavior: contain;
    padding: var(--space-2);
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
    color: var(--color-ink-2);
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
    .user-menu { position: static; }
    .user-menu__panel { top: calc(100% + var(--space-1)); }

    .user-menu__name, .user-menu__chevron {
      display: none;
    }

    .user-menu__trigger {
      min-width: 40px;
      justify-content: center;
      padding: var(--space-1);
    }
  }
</style>
