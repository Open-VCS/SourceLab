<script lang="ts">
  import { untrack } from 'svelte';
  import { getTeamIssueBoard, type TeamIssueBoardPage } from '$lib/api/issue-board';
  import { authState } from '$lib/auth.svelte';
  import IssueBoardColumns from '$lib/components/IssueBoardColumns.svelte';

  let { teamId }: { teamId: string } = $props();
  let data = $state<TeamIssueBoardPage>();
  let loading = $state(true);
  let error = $state('');
  let requestedPage = $state(1);
  let generation = 0;

  async function load(team: string, page: number) {
    const request = ++generation;
    loading = true;
    error = '';
    data = undefined;
    requestedPage = page;
    try {
      const result = await getTeamIssueBoard(team, page);
      if (request === generation) data = result;
    } catch (cause) {
      if (request === generation) error = cause instanceof Error ? cause.message : 'Could not load the team issue board.';
    } finally {
      if (request === generation) loading = false;
    }
  }

  $effect(() => {
    const team = teamId;
    if (authState.user?.id) untrack(() => void load(team, 1));
    else {
      data = undefined;
      loading = false;
    }
    return () => { generation++; };
  });
</script>

<section class="team-board" aria-labelledby="team-issue-board-title">
  <header>
    <h2 id="team-issue-board-title">Team issue board</h2>
    <p>See cards from repository boards you can access. To add or move a card, open its repository’s issue board.</p>
  </header>
  {#if loading}
    <p role="status">Loading team issue board…</p>
  {:else if error}
    <p role="alert">{error}</p>
    <button type="button" onclick={() => void load(teamId, requestedPage)}>Retry</button>
  {:else if data}
    {#if data.cards.length}
      <IssueBoardColumns cards={data.cards}
        issueHref={(card) => `/${encodeURIComponent(card.repository_owner)}/${encodeURIComponent(card.repository_slug)}/issues/${card.issue_id}`}
        repositoryLabel={(card) => `${card.repository_owner}/${card.repository_slug}`} />
    {:else}
      <p>No cards on this page.</p>
    {/if}
    <nav aria-label="Team issue board pages">
      <button type="button" disabled={requestedPage === 1} onclick={() => void load(teamId, requestedPage - 1)}>Previous</button>
      <span>Page {requestedPage}</span>
      <button type="button" disabled={!data.has_more} onclick={() => void load(teamId, requestedPage + 1)}>Next</button>
      <button type="button" onclick={() => void load(teamId, requestedPage)}>Refresh</button>
    </nav>
  {/if}
</section>

<style>
  .team-board, header { min-width: 0; display: grid; gap: var(--space-3); }
  h2, p { margin: 0; }
  p { color: var(--color-ink-2); }
  p[role='alert'] { color: var(--color-status-error); }
  nav { display: flex; align-items: center; flex-wrap: wrap; gap: var(--space-2); }
</style>
