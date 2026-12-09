<script lang="ts">
  import type { SyntaxToken } from '$lib/repositories/syntax-language';
  let { text, tokens }: { text: string; tokens?: readonly SyntaxToken[] } = $props();
</script>

{#if tokens?.length}{#each tokens as token, index (index)}{#if token.classes}<span class={token.classes}>{token.text}</span>{:else}{token.text}{/if}{/each}{:else}{text || ' '}{/if}
