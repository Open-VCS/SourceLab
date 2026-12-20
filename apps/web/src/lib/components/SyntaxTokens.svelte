<script lang="ts">
  import type { SyntaxToken } from '$lib/repositories/syntax-language';
  let { text, tokens, showWhitespace = false }: { text: string; tokens?: readonly SyntaxToken[]; showWhitespace?: boolean } = $props();
</script>

{#snippet source(value: string)}
  {#if showWhitespace && /[ \t]/.test(value)}{#each value.match(/ +|\t|[^ \t]+/g) ?? [] as part, index (index)}{#if part.startsWith(' ')}<span class="spaces">{part}</span>{:else if part === '\t'}<span class="tab">{part}</span>{:else}{part}{/if}{/each}{:else}{value}{/if}
{/snippet}

{#if tokens?.length}{#each tokens as token, index (index)}{#if token.classes}<span class={token.classes}>{@render source(token.text)}</span>{:else}{@render source(token.text)}{/if}{/each}{:else}{@render source(text || ' ')}{/if}

<style>
  /* Paint beneath the original characters so selection, accessible text and
     copying return the source, never the guide glyphs. */
  .spaces { background: radial-gradient(circle, var(--color-ink-3) 0 .075em, transparent .09em) left center / 1ch 100% repeat-x; }
  .tab { background: linear-gradient(var(--color-ink-3), var(--color-ink-3)) center / calc(100% - .3ch) 1px no-repeat,
    linear-gradient(45deg, transparent 42%, var(--color-ink-3) 43% 57%, transparent 58%) right .1ch top calc(50% - .1em) / .33em .25em no-repeat,
    linear-gradient(-45deg, transparent 42%, var(--color-ink-3) 43% 57%, transparent 58%) right .1ch top calc(50% + .1em) / .33em .25em no-repeat; }
</style>
