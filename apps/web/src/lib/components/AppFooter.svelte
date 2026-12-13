<script lang="ts">
  import { resolve } from '$app/paths';
  import { instanceInfo } from '$lib/instance-info.svelte';
  import { authState } from '$lib/auth.svelte';
</script>

<footer class="app-footer" class:workspace={authState.isAuthenticated}>
  <span>{instanceInfo.name}</span>
  {#if instanceInfo.webPolicyPublished}<a href={resolve('/terms')}>Terms of Service and Privacy Policy</a>{/if}
  <span>Native + self-managed by design</span>
</footer>

<style>
  .app-footer {
    display: flex; flex-wrap: wrap; gap: 12px;
    justify-content: space-between;
    width: min(var(--layout-forge), calc(100% - var(--space-6) * 2));
    margin: 0 auto;
    padding: var(--space-5) 0 var(--space-6);
    border-top: var(--border-width) solid var(--color-line-1);
    color: var(--color-ink-3);
    font: var(--type-overline) var(--font-mono);
  }

  .app-footer a { color: var(--color-ink-2); text-underline-offset: .2em; }

  .app-footer.workspace { width: calc(100% - var(--space-6) * 2); }

  @media (max-width: 640px) {
    .app-footer.workspace { width: calc(100% - var(--space-3) * 2); }
    .app-footer {
      align-items: flex-start;
      flex-direction: column;
      gap: var(--space-3);
    }
  }
</style>
