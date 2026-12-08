<script lang="ts">
  import type { WorkPullMergeChecklistItem } from '$lib/api/work';

  let { checks, failed = false, checking = false }: {
    checks?: WorkPullMergeChecklistItem[];
    failed?: boolean;
    checking?: boolean;
  } = $props();
  const labels: Record<WorkPullMergeChecklistItem['key'], string> = {
    pull_state: 'Pull request state',
    source_revision: 'Source revision',
    target_revision: 'Target revision',
    approvals: 'Independent approvals',
    change_requests: 'Requests for changes',
    required_revision_checks: 'Required external checks',
    previous_attempt: 'Previous merge attempt',
    native_conflicts: 'File conflicts',
  };
  const states: Record<WorkPullMergeChecklistItem['status'], string> = {
    passed: 'Passed', failed: 'Blocked', unavailable: 'Unavailable', not_checked: 'Not checked', pending: 'Pending',
  };
  const rows = $derived(Object.entries(labels).map(([key, label]) => {
    const check = checks?.find((row) => row.key === key);
    const unavailable = failed && key !== 'native_conflicts';
    return { key, label, status: check?.status ?? (unavailable ? 'unavailable' : 'not_checked'),
      detail: check?.detail ?? (key === 'native_conflicts' ? 'Lore checks for file conflicts while preparing a merge.' : '') };
  }));
</script>

<section class="checklist" aria-labelledby="pr-readiness-title" aria-busy={checking}>
  <h3 id="pr-readiness-title">Merge readiness checklist</h3>
  <ul>
    {#each rows as item (item.key)}
      <li>
        <div class="title"><strong>{item.label}</strong><span class={item.status}>{states[item.status]}</span></div>
        {#if item.detail}<p>{item.detail}</p>{/if}
      </li>
    {/each}
  </ul>
</section>

<style>
  .checklist { margin-block: var(--space-3); min-width: 0; border: 1px solid var(--color-line-1); border-radius: var(--radius-control); background: var(--color-surface-2); }
  h3 { margin: 0; padding: var(--space-2) var(--space-3); font: 650 var(--type-meta) var(--font-ui); }
  ul { list-style-type: none; margin: 0; padding: 0; }
  li { border-top: 1px solid var(--color-line-1); padding: var(--space-2) var(--space-3); overflow-wrap: anywhere; }
  .title { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--space-1) var(--space-3); font: var(--type-meta) var(--font-ui); }
  .title strong { font-weight: 600; }
  .title span { padding: 1px var(--space-2); border: 1px solid var(--color-line-2); border-radius: var(--radius-pill); font: 650 var(--type-caption) var(--font-ui); }
  .passed { color: var(--color-signal-1); background: var(--color-surface-selected); }
  .failed { color: var(--color-status-error); }
  .pending, .unavailable { color: var(--color-status-attention); }
  .not_checked { color: var(--color-ink-2); }
  p { margin: var(--space-1) 0 0; color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
</style>
