<script lang="ts">
  import type { Theme } from '$lib/api/themes';
  import { themeStyle } from '$lib/themes';
  import Icon from '$lib/components/Icon.svelte';
  let {theme}: {theme: Theme} = $props();
</script>
<div class="previews">
  {#each ['light','dark'] as scheme}
    <section style={themeStyle(theme)} style:color-scheme={scheme}>
      <small>{scheme} preview</small>
      <article>
        <strong><Icon name="folder"/> studio / atlas</strong>
        <p>Review changes to the main branch.</p>
        <span>Open pull request</span>
      </article>
    </section>
  {/each}
</div>
<style>
  .previews { display: grid; grid-template-columns: repeat(auto-fit,minmax(min(235px,100%),1fr)); overflow: hidden; border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); }
  section { padding: var(--space-5); background: var(--color-canvas); color: var(--color-ink-1); font: var(--type-body) var(--font-ui); }
  small { text-transform: uppercase; letter-spacing: .08em; color: var(--color-ink-3); }
  article { margin-top: var(--space-3); background: var(--glass-tint); padding: var(--space-4); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); box-shadow: 0 5px 18px var(--glass-shadow); }
  p { color: var(--color-ink-3); }
  span { display: inline-block; padding: var(--space-2); background: var(--color-signal-1); color: var(--color-canvas); border-radius: var(--radius-control); }
</style>
