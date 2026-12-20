<script lang="ts">
  import { onDestroy } from 'svelte';
  import Icon from '$lib/components/Icon.svelte';
  import { loreSchemeFromRemote } from '$lib/lore';

  let {
    loreRemoteUrl,
  }: { loreRemoteUrl: string | null } = $props();

  const cloneTabs = [{ id: 'lore-url', name: 'Lore URL' }, { id: 'lore-cli', name: 'Lore CLI' }] as const;
  type CloneTab = typeof cloneTabs[number]['id'];

  const componentId = $props.id();
  const panelId = `${componentId}-clone`;
  const tabPanelId = `${panelId}-method`;
  const valueId = `${panelId}-value`;
  const cloneTabId = (tab: CloneTab) => `${panelId}-${tab}`;

  let dropdown = $state<HTMLDivElement>();
  let trigger = $state<HTMLButtonElement>();
  let menu = $state<HTMLElement>();
  let valueInput = $state<HTMLInputElement>();
  let isOpen = $state(false);
  let activeTab: CloneTab = $state('lore-url');
  let copyResult = $state<{ value: string; state: 'copied' | 'manual' }>();
  let copyAttempt = 0;
  let copyTimer: ReturnType<typeof setTimeout> | undefined;

  const scheme = $derived(loreSchemeFromRemote(loreRemoteUrl ?? ''));

  const currentUrl = $derived(
    activeTab === 'lore-url'
      ? loreRemoteUrl ?? ''
      : `lore clone ${loreRemoteUrl ?? ''}`,
  );
  const currentLabel = $derived(
    activeTab === 'lore-url' ? 'Lore URL' : 'Lore CLI command',
  );

  const copyFeedback = $derived(copyResult?.value === currentUrl ? copyResult.state : undefined);
  const copied = $derived(copyFeedback === 'copied');

  function resetCopyFeedback(): void {
    copyAttempt++;
    clearTimeout(copyTimer);
    copyResult = undefined;
  }

  onDestroy(resetCopyFeedback);

  const close = (restoreFocus = false): void => {
    isOpen = false;
    resetCopyFeedback();
    if (restoreFocus) trigger?.focus();
  };

  const toggle = (): void => {
    if (isOpen) close();
    else isOpen = true;
  };

  function chooseTab(tab: CloneTab): void {
    activeTab = tab;
    resetCopyFeedback();
  }

  function handleTabKey(event: KeyboardEvent): void {
    let next: CloneTab;
    switch (event.key) {
      case 'ArrowLeft':
      case 'ArrowRight':
        next = activeTab === 'lore-url' ? 'lore-cli' : 'lore-url';
        break;
      case 'Home':
        next = 'lore-url';
        break;
      case 'End':
        next = 'lore-cli';
        break;
      default:
        return;
    }
    event.preventDefault();
    chooseTab(next);
    document.getElementById(cloneTabId(next))?.focus();
  }

  // The toolbar wraps on mobile: right-aligning to a left-hand trigger
  // puts the popup offscreen. Clamp to the visible viewport and choose
  // the nearer side with enough room, without hiding overflow on the page.
  $effect(() => {
    if (!isOpen || !trigger || !menu) return;
    const button = trigger;
    const panel = menu;
    const viewport = window.visualViewport;
    const update = (): void => {
      const edge = 12;
      const gap = 8;
      const vw = viewport?.width || window.innerWidth;
      const vh = viewport?.height || window.innerHeight;
      const vx = viewport?.offsetLeft ?? 0;
      const vy = viewport?.offsetTop ?? 0;
      const anchor = button.getBoundingClientRect();
      if (anchor.height && (anchor.bottom <= vy || anchor.top >= vy + vh)) {
        close();
        return;
      }
      const width = Math.max(1, Math.min(400, vw - 2 * edge));
      panel.style.width = `${width}px`;
      const below = vy + vh - edge - anchor.bottom - gap;
      const above = anchor.top - gap - vy - edge;
      const desired = panel.scrollHeight + panel.offsetHeight - panel.clientHeight;
      const openAbove = below < desired && above > below;
      // Limit scrolling by available room, not by the rounded content size.
      const available = Math.max(1, openAbove ? above : below);
      const height = Math.min(desired, available);
      const left = Math.min(Math.max(anchor.right - width, vx + edge), vx + vw - edge - width);
      const top = openAbove ? anchor.top - gap - height : anchor.bottom + gap;
      panel.style.left = `${left}px`;
      panel.style.top = `${Math.max(vy + edge, top)}px`;
      panel.style.maxHeight = `${available}px`;
    };

    update();
    const observer = typeof ResizeObserver === 'undefined' ? undefined : new ResizeObserver(update);
    observer?.observe(button);
    observer?.observe(panel);
    window.addEventListener('resize', update);
    window.addEventListener('scroll', update, { capture: true, passive: true });
    viewport?.addEventListener('resize', update);
    viewport?.addEventListener('scroll', update);
    return () => {
      observer?.disconnect();
      window.removeEventListener('resize', update);
      window.removeEventListener('scroll', update, true);
      viewport?.removeEventListener('resize', update);
      viewport?.removeEventListener('scroll', update);
    };
  });

  const copyToClipboard = async (): Promise<void> => {
    resetCopyFeedback();
    const attempt = copyAttempt;
    const value = currentUrl;
    const previousFocus = document.activeElement;
    const stillCurrent = () => isOpen && attempt === copyAttempt && value === currentUrl;

    try {
      await navigator.clipboard.writeText(value);
      if (!stillCurrent()) return;
      copyResult = { value, state: 'copied' };
      copyTimer = setTimeout(() => {
        if (attempt === copyAttempt) copyResult = undefined;
      }, 2000);
    } catch {
      if (!stillCurrent()) return;
      copyResult = { value, state: 'manual' };
      if (document.activeElement === previousFocus) {
        valueInput?.focus();
        valueInput?.select();
      }
    }
  };

  const handleKeydown = (event: KeyboardEvent): void => {
    if (event.key === 'Escape' && isOpen && !event.defaultPrevented) {
      event.preventDefault();
      close(dropdown?.contains(document.activeElement));
    }
  };

  function handlePointer(event: PointerEvent): void {
    if (isOpen && event.target instanceof Node && !dropdown?.contains(event.target)) close();
  }
</script>

<svelte:window onkeydown={handleKeydown} onpointerdown={handlePointer} />

<div class="code-dropdown" bind:this={dropdown}>
  <button
    class="code-button"
    type="button"
    aria-expanded={isOpen}
    aria-controls={isOpen ? panelId : undefined}
    bind:this={trigger}
    onclick={toggle}
  >
    <Icon name="download" />
    <span>Code</span>
    <Icon name="chevron-down" />
  </button>

  {#if isOpen}
    <section class="code-menu overlay-glass" aria-label="Clone with Lore" id={panelId} bind:this={menu}>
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
          {#each cloneTabs as tab (tab.id)}
            <button
              type="button"
              role="tab"
              id={cloneTabId(tab.id)}
              aria-controls={tabPanelId}
              aria-selected={activeTab === tab.id}
              tabindex={activeTab === tab.id ? 0 : -1}
              class:tabs__tab--active={activeTab === tab.id}
              class="tabs__tab"
              onclick={() => chooseTab(tab.id)}
              onkeydown={handleTabKey}
            >{tab.name}</button>
          {/each}
        </div>

        <div class="code-menu__url-area" role="tabpanel" id={tabPanelId} aria-labelledby={cloneTabId(activeTab)}>
          <label for={valueId} class="sr-only">{currentLabel}</label>
          <input
            id={valueId}
            class="clone-url-input"
            bind:this={valueInput}
            type="text"
            readonly
            value={currentUrl}
            onfocus={(e) => (e.currentTarget as HTMLInputElement).select()}
          />
          <button
            type="button"
            class="copy-button"
            data-success={copied} class:copy-button--copied={copied}
            aria-label={copied ? 'Copied' : 'Copy to clipboard'}
            onclick={() => { void copyToClipboard(); }}
          >
            {#if copied}
              <Icon name="check" />
            {:else}
              <Icon name="copy" />
            {/if}
          </button>
        </div>

        <p class="sr-only" role="status">{copied ? 'Copied to clipboard.' : ''}</p>
        {#if copyFeedback === 'manual'}
          <p class="code-menu__hint" role="alert">Could not copy automatically. Copy the text manually.</p>
        {/if}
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
    </section>
  {/if}
</div>

<style>

  .code-button {
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
    min-height: 40px;
    padding: var(--space-2) var(--space-3);
    border: var(--border-width) solid var(--color-signal-1);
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
    position: fixed;
    z-index: var(--z-popover);
    width: min(400px, calc(100vw - var(--space-8)));
    overflow: auto;
    padding: var(--space-4);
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
    color: var(--color-ink-2);
    font: var(--type-caption) var(--font-ui);
    line-height: 1.5;
  }
  .code-menu__hint a {
    color: var(--color-signal-1);
  }

  .code-menu__unavailable {
    margin: 0;
    color: var(--color-ink-2);
    font: var(--type-body) var(--font-ui);
  }

  .code-menu__tabs {
    display: flex;
    gap: 0;
    margin-bottom: var(--space-3);
    border: var(--border-width) solid var(--color-line-1);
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
  .tabs__tab:focus-visible {
    outline-offset: -3px;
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
    min-width: 0;
    min-height: 40px;
    padding: var(--space-2) var(--space-3);
    border: var(--border-width) solid var(--color-line-1);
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
    flex: 0 0 40px;
    min-height: 40px;
    padding: 0;
    border: var(--border-width) solid var(--color-line-1);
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
