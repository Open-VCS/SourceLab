<script lang="ts">
  let { label, accept, describedBy, disabled = false, onselect }: {
    label: string;
    accept?: string;
    describedBy?: string;
    disabled?: boolean;
    onselect: (file: File) => void | Promise<void>;
  } = $props();

  let input: HTMLInputElement;

  function select(element: HTMLInputElement) {
    const file = element.files?.[0];
    element.value = '';
    if (file) void onselect(file);
  }
</script>

<button class="button" type="button" aria-describedby={describedBy} {disabled} onclick={() => input.click()}>
  {label}
</button>
<input hidden type="file" bind:this={input} {accept} {disabled} onchange={(event) => select(event.currentTarget)} />

<style>
  button {
    justify-self: start;
    min-height: 40px;
    padding: var(--space-2) var(--space-3);
    border: var(--border-width) solid var(--color-line-2);
    border-radius: var(--radius-control);
    background: var(--color-surface-1);
    color: var(--color-ink-1);
    font: inherit;
    cursor: pointer;
  }

  button:enabled:hover {
    background: var(--color-surface-2);
    color: var(--color-signal-1);
  }

  button:disabled {
    opacity: .6;
    cursor: default;
  }

  @media (pointer: coarse) {
    button { min-height: 44px; }
  }
</style>
