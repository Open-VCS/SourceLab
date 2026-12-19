<script lang="ts">
  import { afterNavigate, goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { authState } from '$lib/auth.svelte';
  import { readWebPolicy } from '$lib/api/web-policy';
  import { page } from '$app/state';
  import { refreshPreviewPlugins } from '$lib/preview-plugins.svelte';
  import { onMount, type Snippet } from 'svelte';
  import '../app.css';
  import AppFooter from '$lib/components/AppFooter.svelte';
  import AppHeader from '$lib/components/AppHeader.svelte';
  import InstanceAnnouncements from '$lib/components/InstanceAnnouncements.svelte';

  import { applyAppearance, observeGuestScheme } from '$lib/appearance.svelte';
  import { instanceInfo } from '$lib/instance-info.svelte';
  $effect(applyAppearance);
  onMount(observeGuestScheme);

  function requirePolicy() {
    if (!/^\/terms\/?$/.test(window.location.pathname)) void goto(resolve('/terms'), { replaceState: true });
  }
  $effect(() => {
    const current = page.url.pathname;
    if (!instanceInfo.webPolicyRequired || !authState.isAuthenticated || /^\/terms\/?$/.test(current)) return;
    const request = new AbortController();
    void readWebPolicy(true, request.signal).then((policy) => {
      if (!request.signal.aborted && policy.required && policy.signed_in && !policy.accepted) requirePolicy();
    }).catch(() => { /* The server gate remains authoritative. */ });
    return () => request.abort();
  });

  const isAdminWorkspace = $derived(
    page.route.id === '/admin' || (page.route.id?.startsWith('/admin/') ?? false),
  );

  let favicon = $state<HTMLLinkElement | null>(null);
  let touchIcon = $state<HTMLLinkElement | null>(null);
  let defaultFavicon = '';
  let defaultTouch = '';

  function isViewerRoute(): boolean {
    const route = page.route.id;
    if (route) {
      return route === '/[username]/[reponame]' || route === '/[username]/[reponame]/compare' ||
        route === '/dashboard/pulls/[id]' || route === '/[username]/[reponame]/pulls/[id]';
    }
    const path = window.location.pathname;
    return /^\/dashboard\/pulls\/(?!new(?:\/|$))[^/]+\/?$/.test(path) ||
      /^\/(?!(?:admin|dashboard|repositories|@me)(?:\/|$))[^/]+\/[^/]+(?:\/compare|\/pulls\/(?!new(?:\/|$))[^/]+)?\/?$/.test(path);
  }

  function refreshViewerRoute(force = false) {
    if (isViewerRoute()) void refreshPreviewPlugins({ force });
  }

  // Hydration has one read. A later navigation or tab return may follow an
  // administrator change elsewhere, so do not join a pre-transition read.
  afterNavigate(({ type, from, to }) => {
    refreshViewerRoute(type !== 'enter');
    if (type !== 'enter' && from?.route.id !== to?.route.id && document.documentElement.dataset.motion !== 'disabled') document.getElementById('main-content')?.classList.add('page-enter');
  });

  onMount(() => {
    favicon = document.querySelector('link[rel="icon"]');
    touchIcon = document.querySelector('link[rel="apple-touch-icon"]');
    defaultFavicon = favicon?.href ?? '';
    defaultTouch = touchIcon?.href ?? '';
    function refreshOnReturn() {
      if (document.visibilityState === 'visible') refreshViewerRoute(true);
    }
    document.addEventListener('visibilitychange', refreshOnReturn);
    window.addEventListener('sourcelab:web-policy-required', requirePolicy);
    return () => {
      document.removeEventListener('visibilitychange', refreshOnReturn);
      window.removeEventListener('sourcelab:web-policy-required', requirePolicy);
    };
  });

  $effect(() => {
    const icon = instanceInfo.iconURL;
    if (favicon) {
      if (icon) favicon.removeAttribute('type');
      else favicon.type = 'image/svg+xml';
      favicon.href = icon ?? defaultFavicon;
    }
    if (touchIcon) touchIcon.href = icon ? `${icon}&size=192` : defaultTouch;
  });

  let { children }: { children: Snippet } = $props();
</script>

<a class="skip-link" href="#main-content">Skip to main content</a>
<div class="app-shell" class:admin-shell={isAdminWorkspace} class:error-shell={page.error !== null}>
  <AppHeader />
  <InstanceAnnouncements />
  {#if instanceInfo.readOnly}
    <p class="read-only-notice" role="status"><strong>Read-only mode.</strong> You can browse, but changes are disabled.</p>
  {/if}
  <main id="main-content" onanimationend={(event) => { if (event.target === event.currentTarget) event.currentTarget.classList.remove("page-enter"); }}>
    {@render children()}
  </main>
  {#if !isAdminWorkspace}<AppFooter />{/if}
</div>

<style>
  .app-shell { display: contents; }
  .read-only-notice {
    margin: 0;
    padding: var(--space-2) var(--space-4);
    background: var(--color-surface-2);
    color: var(--color-ink-1);
    border-bottom: var(--border-width) solid var(--color-line-2);
    text-align: center;
  }
  .app-shell:is(.admin-shell, .error-shell) {
    display: flex;
    flex-direction: column;
    min-height: 100dvh;
  }
  .admin-shell > main {
    flex: 1;
    display: grid;
    min-width: 0;
  }
  .error-shell > main { flex: 1; display: grid; place-items: center; min-width: 0; padding: var(--space-5); }

  .skip-link {
    position: absolute;
    top: var(--space-2);
    left: var(--space-2);
    z-index: var(--z-popover, 20);
    padding: var(--space-2) var(--space-3);
    transform: translateY(-150%);
    border-radius: var(--radius-control);
    color: var(--color-canvas);
    background: var(--color-signal-1);
  }

  .skip-link:focus { transform: translateY(0); }

</style>
