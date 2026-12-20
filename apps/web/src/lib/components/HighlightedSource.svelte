<script lang="ts">
  import { type SyntaxToken, syntaxLanguageForPath } from '$lib/repositories/syntax-language';
  import SyntaxTokens from './SyntaxTokens.svelte';

  let { path, text }: { path: string; text: string } = $props();
  const language = $derived(syntaxLanguageForPath(path));
  let tokens = $state.raw<readonly SyntaxToken[]>();

  $effect(() => {
    const source = text;
    const grammar = language;
    let active = true;
    tokens = undefined;
    if (source && grammar) {
      void import('$lib/repositories/syntax-highlight').then(({ highlightSource }) => {
        if (active) tokens = highlightSource(source, grammar);
      }).catch(() => {}); // The original text remains visible if the chunk fails to load.
    }
    return () => { active = false; };
  });
</script>

<span class="syntax-code" data-language={language ?? 'text'}>{#if tokens?.length}<SyntaxTokens {text} {tokens} />{:else}{text}{/if}</span>
