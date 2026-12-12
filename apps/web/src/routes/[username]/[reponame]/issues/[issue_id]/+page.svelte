<script lang="ts">
  import { page } from '$app/state';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import IssuePageStatus from '../IssuePageStatus.svelte';
  import IssueDetail from './IssueDetail.svelte';

  initialiseAuth();
  const { username, reponame, issue_id: issueId } = $derived(page.params);
  const scope = $derived(JSON.stringify([username, reponame, issueId, authState.user?.id]));
</script>

{#if authState.status === 'loading' || !username || !reponame || !issueId}
  <IssuePageStatus loadingText="Loading issue…" />
{:else}
  {#key scope}
    <IssueDetail {username} {reponame} {issueId} />
  {/key}
{/if}
