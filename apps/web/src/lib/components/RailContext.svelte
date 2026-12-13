<script lang="ts">
  import type { Snippet } from 'svelte';
  let { caption, title, compact, icon, href, repositoryIcon = false }: {
    caption: string; title: string; compact: boolean; icon: Snippet; href?: string; repositoryIcon?: boolean;
  } = $props();
</script>

{#snippet identity()}
  <span class="stamp" class:branded={!repositoryIcon} class:repository-avatar-surface={repositoryIcon} aria-hidden="true">{@render icon()}</span>
  <span class="identity"><small>{caption}</small><strong>{title}</strong></span>
{/snippet}
{#if href}
  <a class="context" class:compact {href} aria-label={title} title={caption+' / '+title}>{@render identity()}</a>
{:else}
  <div class="context" class:compact title={title}>{@render identity()}</div>
{/if}

<style>
  .context {
    position: relative; display: flex; min-width: 0; align-items: center; gap: 10px;
    height: 70px; padding-inline: 10px; isolation: isolate; overflow: hidden;
    border-bottom: var(--border-width) solid var(--color-line-1);
    text-decoration: none; color: var(--color-ink-1);
  }
  .context::before {
    content: ''; position: absolute; inset: 0; z-index: -1;
    background: repeating-linear-gradient(-60deg, var(--brand) 0 1px,transparent 1px 6px);
    mask-image: linear-gradient(250deg,black,transparent 48%); opacity: .26;
  }
  .stamp {
    display: grid; place-items: center; flex: none; width: 34px; height: 34px;
    font: 800 var(--type-meta) var(--font-ui); border-radius: var(--radius-control);
  }
  .stamp.branded { color: var(--brand-ink); background: var(--brand); }
  .stamp :global(svg) { width: 19px; height: 19px; }
  .identity { display: grid; min-width: 0; gap: 2px; transition: opacity var(--motion-fast); }
  strong,small { white-space: nowrap; text-overflow: ellipsis; overflow:hidden; }
  strong { font: 750 var(--type-body) var(--font-ui); letter-spacing: -.025em; }
  small { color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .compact { justify-content:center; padding:0; gap:0; }
  .compact .identity { position:absolute; opacity:0; pointer-events:none; }
  a:hover strong { color:var(--color-signal-1); }
</style>
