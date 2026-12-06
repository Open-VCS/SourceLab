<script lang="ts">
  import Icon from '$lib/components/Icon.svelte';
  import { loreSchemeFromRemote } from '$lib/lore';

  let {
    loreRemoteUrl,
  }: { loreRemoteUrl: string | null } = $props();

  let isOpen = $state(false);
  let activeTab: 'lore-url' | 'lore-cli' = $state('lore-url');
  let copied = $state(false);

  const scheme = $derived(loreSchemeFromRemote(loreRemoteUrl ?? ''));

  const currentUrl = $derived(
    activeTab === 'lore-url'
      ? loreRemoteUrl ?? ''
      : `lore clone ${loreRemoteUrl ?? ''}`,
  );
  const currentLabel = $derived(
    activeTab === 'lore-url' ? 'Lore URL' : 'Lore CLI command',
  );

  const toggle = (): void => {
    isOpen = !isOpen;
    copied = false;
  };

  const close = (): void => {
    isOpen = false;
    copied = false;
  };

  const copyToClipboard = async (): Promise<void> => {
    try {
      await navigator.clipboard.writeText(currentUrl);
      copied = true;
      setTimeout(() => {
        copied = false;
      }, 2000);
    } catch {
      // clipboard write failed — silently ignore
    }
  };

  const handleKeydown = (event: KeyboardEvent): void => {
    if (event.key === 'Escape' && isOpen) {
      event.preventDefault();
      close();
    }
  };
</script>

<svelte:window onkeydown={handleKeydown} />

<div class="code-dropdown">
  <button
    class="code-button"
    type="button"
    aria-expanded={isOpen}
    aria-haspopup="menu"
    onclick={toggle}
  >
    <Icon name="download" />
    <span>Code</span>
    <Icon name="chevron-down" />
  </button>

  {#if isOpen}
    <!-- svelte-ignore a11y_click_events_have_key_events a11y_no_static_element_interactions -->
    <div class="code-menu" role="menu" tabindex="-1" onclick={close}>
      {#if loreRemoteUrl}
        <div class="code-menu__header" role="presentation">
          <span>Clone with Lore</span>
          <span
            class="code-menu__scheme"
            title={scheme === 'lores'
              ? 'Encrypted Lore transport'
              : 'Lore transport'}
          >{scheme}://</span>
        </div>

        <div class="code-menu__tabs" role="tablist" aria-label="Clone method">
          <button
            type="button"
            role="tab"
            aria-selected={activeTab === 'lore-url'}
            class:tabs__tab--active={activeTab === 'lore-url'}
            class="tabs__tab"
            onclick={(e) => {
              e.stopPropagation();
              activeTab = 'lore-url';
              copied = false;
            }}
          >Lore URL</button>
          <button
            type="button"
            role="tab"
            aria-selected={activeTab === 'lore-cli'}
            class:tabs__tab--active={activeTab === 'lore-cli'}
            class="tabs__tab"
            onclick={(e) => {
              e.stopPropagation();
              activeTab = 'lore-cli';
              copied = false;
            }}
          >Lore CLI</button>
        </div>

        <div class="code-menu__url-area" role="tabpanel">
          <label for="clone-url" class="sr-only">{currentLabel}</label>
          <input
            id="clone-url"
            class="clone-url-input"
            type="text"
            readonly
            value={currentUrl}
            onfocus={(e) => (e.currentTarget as HTMLInputElement).select()}
          />
          <button
            type="button"
            class="copy-button"
            class:copy-button--copied={copied}
            aria-label={copied ? 'Copied' : 'Copy to clipboard'}
            onclick={(e) => {
              e.stopPropagation();
              void copyToClipboard();
            }}
          >
            {#if copied}
              <Icon name="check" />
            {:else}
              <Icon name="copy" />
            {/if}
          </button>
        </div>

        <p class="code-menu__hint">
          Clone access uses your Lore personal access token. Create one in
          <a href="/@me/preferences">Preferences</a>
          and run the login command shown there before cloning.
        </p>
      {:else}
        <div class="code-menu__header" role="presentation">
          Clone with Lore
        </div>
        <p class="code-menu__unavailable">
          Lore remote URL is not available. The Lore server may not be configured.
        </p>
      {/if}
    </div>
  {/if}
</div>

<style>
  .code-dropdown { position: relative; }

  .code-button {
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
    min-height: 40px;
    padding: var(--space-2) var(--space-3);
    border: 1px solid var(--color-signal-1);
    border-radius: var(--radius-control);
    color: var(--color-canvas);
    background: var(--color-signal-1);
    font: 500 var(--type-caption) var(--font-ui);
    cursor: pointer;
  }
  .code-button:hover {
    background: var(--color-signal-2, var(--color-signal-1));
    filter: brightness(1.1);
  }

  .code-menu {
    position: absolute;
    top: calc(100% + var(--space-2));
    right: 0;
    z-index: var(--z-popover);
    width: 400px;
    padding: var(--space-4);
    border: 1px solid var(--color-line-1);
    border-radius: var(--radius-panel);
    background: var(--color-surface-3);
    box-shadow: 0 8px 24px rgba(0, 0, 0, 0.12);
  }

  .code-menu__header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
    margin-bottom: var(--space-3);
    color: var(--color-ink-1);
    font: 600 var(--type-body) var(--font-ui);
  }

  .code-menu__scheme {
    flex: none;
    padding: var(--space-1) var(--space-2);
    border-radius: var(--radius-pill);
    color: var(--color-signal-1);
    background: var(--color-signal-subtle);
    font: var(--type-caption) var(--font-mono);
  }

  .code-menu__hint {
    margin: var(--space-3) 0 0;
    color: var(--color-ink-3);
    font: var(--type-caption) var(--font-ui);
    line-height: 1.5;
  }
  .code-menu__hint a {
    color: var(--color-signal-1);
  }

  .code-menu__unavailable {
    margin: 0;
    color: var(--color-ink-3);
    font: var(--type-body) var(--font-ui);
  }

  .code-menu__tabs {
    display: flex;
    gap: 0;
    margin-bottom: var(--space-3);
    border: 1px solid var(--color-line-1);
    border-radius: var(--radius-control);
    overflow: hidden;
  }

  .tabs__tab {
    flex: 1;
    min-height: 36px;
    padding: var(--space-1) var(--space-3);
    border: 0;
    border-radius: 0;
    color: var(--color-ink-2);
    background: transparent;
    font: 500 var(--type-caption) var(--font-ui);
    cursor: pointer;
  }
  .tabs__tab:hover {
    color: var(--color-ink-1);
    background: var(--color-surface-selected);
  }
  .tabs__tab--active {
    color: var(--color-signal-1);
    background: var(--color-surface-selected);
  }

  .code-menu__url-area {
    display: flex;
    gap: var(--space-2);
  }

  .clone-url-input {
    flex: 1;
    min-height: 40px;
    padding: var(--space-2) var(--space-3);
    border: 1px solid var(--color-line-1);
    border-radius: var(--radius-control);
    color: var(--color-ink-2);
    background: var(--color-surface-1);
    font: var(--type-caption) var(--font-mono);
    outline: none;
  }
  .clone-url-input:focus {
    border-color: var(--color-signal-1);
  }

  .copy-button {
    display: flex;
    align-items: center;
    justify-content: center;
    width: 40px;
    min-height: 40px;
    padding: 0;
    border: 1px solid var(--color-line-1);
    border-radius: var(--radius-control);
    color: var(--color-ink-2);
    background: var(--color-surface-1);
    font-size: 16px;
    cursor: pointer;
  }
  .copy-button:hover {
    border-color: var(--color-signal-1);
    color: var(--color-signal-1);
  }
  .copy-button--copied {
    border-color: var(--color-signal-1);
    color: var(--color-signal-1);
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
</style>
