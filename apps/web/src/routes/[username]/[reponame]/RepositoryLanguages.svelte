<script lang="ts">
import Icon from '$lib/components/Icon.svelte';
import { fetchRepositoryLanguages, type RepositoryLanguages } from '$lib/api/repository-languages';

type Props = {
  readonly repoId: string;
  readonly revision: string | null;
};

let { repoId, revision }: Props = $props();
let open = $state(false);
let retry = $state(0);
let result = $state.raw<RepositoryLanguages | null>(null);
let failure = $state(false);

const percent = new Intl.NumberFormat(undefined, { style: 'percent', maximumFractionDigits: 1 });
const colors = ['#45a2c2', '#aa81da', '#e98255', '#d0a737', '#57a784', '#d46f9d'];
const otherColor = '#8791a3';

$effect(() => {
  if (!open || !revision) return;
  const controller = new AbortController();
  void retry;
  result = null;
  failure = false;
  void fetchRepositoryLanguages(repoId, revision, controller.signal)
    .then((next) => {
      if (!controller.signal.aborted) result = next;
    })
    .catch(() => {
      if (!controller.signal.aborted) failure = true;
    });
  return () => controller.abort();
});

function color(name: string, index: number): string {
  return name === 'Other' ? otherColor : colors[index] ?? otherColor;
}

function share(bytes: number, total: number): string {
  const ratio = bytes / total;
  return ratio < 0.001 ? `<${percent.format(0.001)}` : percent.format(ratio);
}
</script>

<section class="repository-languages" aria-label="Languages">
  <details bind:open>
    <summary><span>Languages</span><Icon name="chevron-down" /></summary>
    {#if open}
      {#if !revision}
        <p>No measured revision is available.</p>
      {:else if failure}
        <p role="status">Language breakdown is unavailable.</p>
        <button type="button" onclick={() => retry += 1}>Try again</button>
      {:else if !result}
        <p role="status">Measuring languages…</p>
      {:else if result.bytes === 0}
        <p role="status">No recognised source files at this revision.</p>
      {:else}
        <div class="language-bar" aria-hidden="true">
          {#each result.groups as group, index (group.name)}
            <span style:--share={group.bytes / result.bytes} style:--swatch={color(group.name, index)}></span>
          {/each}
        </div>
        <ul aria-label="Share of recognised source bytes">
          {#each result.groups as group, index (group.name)}
            <li>
              <span class="swatch" style:--swatch={color(group.name, index)} aria-hidden="true"></span>
              <span class="language-name">{group.name}</span>
              <span class="language-percent">{share(group.bytes, result.bytes)}</span>
            </li>
          {/each}
        </ul>
        <p>Share of recognised source bytes, based on filenames.</p>
      {/if}
    {/if}
  </details>
</section>

<style>
  summary {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
    min-height: 28px;
    cursor: pointer;
    color: var(--color-ink-1);
    font: 650 var(--type-meta) var(--font-ui);
    list-style: none;
  }
  summary::-webkit-details-marker { display: none; }
  summary:hover, button:hover { color: var(--color-signal-1); }
  details[open] summary :global(svg) { transform: rotate(180deg); }
  .language-bar {
    display: flex;
    gap: 1px;
    min-width: 0;
    height: 7px;
    margin-block: var(--space-2) var(--space-3);
    border-radius: var(--radius-pill);
    overflow: hidden;
    background: var(--color-surface-3);
  }
  .language-bar > span { flex: var(--share) 1 0; background: var(--swatch); min-width: 0; }
  ul { display: grid; gap: var(--space-1); list-style: none; padding: 0; margin: 0; }
  li { display: grid; grid-template-columns: auto minmax(0, 1fr) auto; gap: var(--space-2); align-items: center; }
  .language-name { color: var(--color-ink-1); overflow-wrap: anywhere; }
  .language-percent { color: var(--color-ink-2); font-variant-numeric: tabular-nums; }
  .swatch { width: 8px; height: 8px; border-radius: 50%; background: var(--swatch); }
  p { margin: var(--space-2) 0 0; color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
  button {
    margin-top: var(--space-1);
    color: var(--color-ink-1);
    background: transparent;
    border: 0;
    padding: var(--space-1) 0;
    text-decoration: underline;
    cursor: pointer;
  }
</style>
