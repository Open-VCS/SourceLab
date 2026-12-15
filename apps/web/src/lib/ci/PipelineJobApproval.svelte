<script lang="ts">
  import { onDestroy } from 'svelte';
  import { changePipelineApproval, type PipelineApprovalContext, type PipelineJobState } from '$lib/api/ci-pool';

  let { repositoryId, runId, job, context, onChange }: {
    repositoryId: string; runId: string; job: PipelineJobState; context: PipelineApprovalContext; onChange: () => void;
  } = $props();
  let busy = $state(false);
  let feedback = $state('');
  let error = $state('');
  const lifetime = new AbortController();
  onDestroy(() => lifetime.abort());
  const date = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short', timeZone: 'UTC' });

  async function decide(revoke?: string) {
    if (busy) return;
    busy = true;
    feedback = '';
    error = '';
    try {
      await changePipelineApproval(repositoryId, runId, job.name, context, revoke, lifetime.signal);
      if (!lifetime.signal.aborted) {
        feedback = revoke ? 'Approval revoked.' : 'Deployment job approved for five minutes.';
        onChange();
      }
    } catch (cause) {
      if (!lifetime.signal.aborted) error = cause instanceof Error ? cause.message : 'Could not update deployment approval.';
    } finally {
      if (!lifetime.signal.aborted) busy = false;
    }
  }
</script>

{#if job.approval}
  <span class="pool-detail">Approved until {date.format(job.approval.expires_at * 1000)} UTC</span>
  <div class="pool-actions">
    <button type="button" disabled={busy} onclick={() => { if (job.approval) void decide(job.approval.id); }}>Revoke approval for {job.name}</button>
  </div>
{:else if job.state === 'awaiting_approval'}
  {#if context.queued_by_you}
    <span class="pool-detail">Another repository administrator must approve this job.</span>
  {:else if context.can_approve}
    <span class="pool-detail">Approve only this job on revision <code>{context.revision}</code>. Approval expires after five minutes.</span>
    <div class="pool-actions">
      <button type="button" disabled={busy} onclick={() => void decide()}>Approve {job.name}</button>
    </div>
  {/if}
{/if}
{#if feedback}<span role="status">{feedback}</span>{/if}
{#if error}<span role="alert">{error}</span>{/if}
