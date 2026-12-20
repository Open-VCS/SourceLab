<script lang="ts" generics="Card extends IssueBoard['cards'][number]">
  import type { Snippet } from 'svelte';
  import { boardLanes, type IssueBoard } from '$lib/api/issue-board';

  let { cards, busy = false, issueHref, repositoryLabel, actions }: {
    cards: Card[];
    busy?: boolean;
    issueHref: (card: Card) => string;
    repositoryLabel?: (card: Card) => string;
    actions?: Snippet<[Card, number, number]>;
  } = $props();
  const id = $props.id();
</script>

<div class="lanes" aria-busy={busy}>
  {#each boardLanes as lane (lane.id)}
    {@const column = cards.filter((card) => card.lane === lane.id)}
    <section class="lane" aria-labelledby={`${id}-lane-${lane.id}`}>
      <h2 id={`${id}-lane-${lane.id}`}>{lane.title} <span>{column.length}</span></h2>
      {#if column.length === 0}<p>No cards.</p>{/if}
      <ol>
        {#each column as card, index (card.issue_id)}
          <li class="card">
            <a id={`board-card-${card.issue_id}`} href={issueHref(card)}>{card.title}</a>
            {#if repositoryLabel}<span class="state">{repositoryLabel(card)}</span>{/if}
            <span class="state">{card.state === 'closed' ? 'Closed issue' : 'Open issue'}</span>
            {@render actions?.(card, index, column.length)}
          </li>
        {/each}
      </ol>
    </section>
  {/each}
</div>

<style>
  .lanes { display: grid; grid-template-columns: repeat(3,minmax(0,1fr)); gap: var(--space-3); align-items: start; }
  .lane, .card { display: grid; min-width: 0; gap: var(--space-2); border: var(--border-width) solid var(--color-line-1); }
  .lane { padding: var(--space-3); border-radius: var(--radius-panel); background: var(--color-surface-2); }
  h2, p, ol { margin: 0; }
  h2 { display: flex; justify-content: space-between; gap: var(--space-2); font: 650 var(--type-body) var(--font-ui); }
  p, h2 span, .state { color: var(--color-ink-2); }
  h2 span, .state { font: var(--type-caption) var(--font-ui); }
  ol { display: grid; gap: var(--space-2); padding: 0; list-style: none; }
  .card { padding: var(--space-2); border-radius: var(--radius-control); background: var(--color-surface-1); overflow-wrap: anywhere; }
  a { color: var(--color-signal-1); width: fit-content; max-width: 100%; }
  a:focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: 2px; }
  @media (max-width: 800px) { .lanes { grid-template-columns: minmax(0,1fr); } }
</style>
