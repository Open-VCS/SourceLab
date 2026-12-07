<script lang="ts">
  import { authState } from '$lib/auth.svelte';
</script>

<footer class="app-footer" class:workspace={authState.isAuthenticated}>
  <span>SourceLab</span>
  <span>Native + self-managed by design</span>
</footer>

<style>
  .app-footer {
    display: flex;
    justify-content: space-between;
    width: min(var(--layout-forge), calc(100% - var(--space-6) * 2));
    margin: 0 auto;
    padding: var(--space-5) 0 var(--space-6);
    border-top: 1px solid var(--color-line-1);
    color: var(--color-ink-3);
    font: var(--type-overline) var(--font-mono);
  }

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
