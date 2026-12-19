<script lang="ts">
  import { appearancePolicy, colorSchemes, setGuestScheme } from '$lib/appearance.svelte';
  import Icon from './Icon.svelte';

  const policy = $derived(appearancePolicy());
</script>

{#if policy.guest}
  <label class="picker">
    <span class="swatch" aria-hidden="true"></span>
    <span>Theme</span>
    <Icon name="chevron-down" />
    <select aria-label="Theme" value={policy.scheme} onchange={(event) => setGuestScheme(event.currentTarget.value)}>
      {#each colorSchemes as option (option.value)}
        <option value={option.value}>{option.label}</option>
      {/each}
    </select>
  </label>
{/if}

<style>
  .picker {
    position: relative;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: var(--space-1);
    min-height: 40px;
    padding: var(--space-1) var(--space-2);
    border: var(--border-width) solid var(--color-line-2);
    border-radius: var(--radius-control);
    background: var(--color-surface-1);
    color: var(--color-ink-2);
    font: 500 var(--type-body) var(--font-ui);
  }
  .picker:hover, .picker:focus-within { border-color: var(--color-signal-1); color: var(--color-ink-1); }
  .picker:has(select:focus-visible) { outline: 2px solid var(--color-signal-1); outline-offset: 2px; }
  .swatch {
    width: .9em;
    height: .9em;
    border: 1.5px solid currentColor;
    border-radius: 50%;
    background: linear-gradient(90deg, currentColor 50%, transparent 50%);
  }
  /* The native picker covers its full label, including the touch target.
     Its own keyboard interaction, focus, and selected option stay intact. */
  select { position: absolute; inset: 0; width: 100%; height: 100%; opacity: 0; cursor: pointer; }
</style>
