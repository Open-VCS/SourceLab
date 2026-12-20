<script lang="ts">
  import { page } from '$app/state';
  import { fetchRepositoryAudit, type RepositoryAuditPage } from '$lib/api/repository-audit';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import { useRepositoryWorkspace } from '$lib/repositories/workspace.svelte';

  initialiseAuth();
  const workspace = useRepositoryWorkspace();
  const owner = $derived(page.params.username ?? '');
  const slug = $derived(page.params.reponame ?? '');
  const rawOffset = $derived(page.url.searchParams.get('offset') ?? '0');
  const offset = $derived(/^\d+$/.test(rawOffset) ? Math.min(Number(rawOffset), 10_000) : 0);
  const auditHref = $derived(`/${encodeURIComponent(owner)}/${encodeURIComponent(slug)}/audit-log`);

  const labels: Record<string, string> = {
    update_settings: 'Updated repository settings',
    create_ci_deployment_target: 'Created a deployment target',
    freeze_ci_deployment_target: 'Froze a deployment target',
    unfreeze_ci_deployment_target: 'Unfroze a deployment target',
    create_label_bot: 'Created a label bot',
    revoke_label_bot: 'Revoked a label bot',
    apply_bot_issue_label: 'Added an issue label by automation',
    archive: 'Archived the repository',
    unarchive: 'Unarchived the repository',
    transfer: 'Transferred repository ownership',
    add_collaborator: 'Added a collaborator',
    update_collaborator: 'Changed a collaborator’s role',
    remove_collaborator: 'Removed a collaborator',
    create_ci_service_identity: 'Created a CI service identity',
    disable_ci_service_identity: 'Disabled a CI service identity and revoked its credentials',
    create_revision_status_credential: 'Created a status-report credential',
    revoke_revision_status_credential: 'Revoked a status-report credential',
    report_revision_status: 'Credential reported a revision status',
    update_pull_settings: 'Updated pull request settings',
    edit_wiki_home: 'Edited the wiki home',
    create_wiki: 'Published the initial native wiki page',
    enable_wiki: 'Enabled the wiki',
    disable_wiki: 'Disabled the wiki',
    create_access_token: 'Created a repository access token',
    revoke_access_token: 'Revoked a repository access token',
    create_registry_credential: 'Created a container registry credential',
    revoke_registry_credential: 'Revoked a container registry credential',
    retry_webhook_delivery: 'Queued a retry for a failed webhook delivery',
    grant_team_reporting_token: 'Granted a Team reporting token access',
    revoke_team_reporting_grant: 'Removed a repository from a Team reporting token',
    revoke_team_reporting_token: 'Revoked a Team reporting token',
    create_metadata_token: 'Created a repository metadata token',
    revoke_metadata_token: 'Revoked a repository metadata token',
    publish_release: 'Published a release',
    edit_release: 'Edited a release',
  };

  const date = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'medium' });
  let loading = $state(true);
  let error = $state('');
  let audit = $state<RepositoryAuditPage | null>(null);

  $effect(() => {
    const username = owner;
    const repository = slug;
    const start = offset;
    loading = true;
    audit = null;
    error = '';
    if (authState.status === 'loading' || !username || !repository) return;
    if (!authState.isAuthenticated) {
      error = 'Sign in as a repository administrator to view the audit log.';
      loading = false;
      return;
    }
    const controller = new AbortController();
    void workspace.repository(username, repository).then(async (repo) => {
      if (controller.signal.aborted) return;
      const permissions = await workspace.permissions(repo.id);
      if (controller.signal.aborted) return;
      if (!permissions.can_admin) {
        error = 'Only repository administrators can view the audit log.';
        return;
      }
      const result = await fetchRepositoryAudit(repo.id, start, controller.signal);
      if (!controller.signal.aborted) audit = result;
    }).catch((cause: unknown) => {
      if (!controller.signal.aborted) error = cause instanceof Error ? cause.message : 'Unable to load the audit log.';
    }).finally(() => {
      if (!controller.signal.aborted) loading = false;
    });
    return () => { controller.abort(); };
  });
</script>

<svelte:head><title>Audit log · {owner}/{slug} · SourceLab</title></svelte:head>

<section class="audit" aria-labelledby="repository-audit-title">
  <header>
    <h1 id="repository-audit-title">Audit log</h1>
    <p>Review recorded administration changes made in SourceLab. Earlier changes and actions in native Lore clients aren’t listed.</p>
  </header>

  {#if loading}
    <p class="notice" role="status">Loading audit log…</p>
  {:else if error}
    <p class="notice" role="alert">{error}</p>
  {:else if audit}
    {#if audit.items.length === 0}
      <p class="notice">{offset ? 'There are no events on this page.' : 'No administration events have been recorded for this repository yet.'}</p>
    {:else}
      <ol class="events" aria-label="Audit events">
        {#each audit.items as event (event.id)}
          <li>
            <div>
              <strong>{labels[event.action] ?? 'Repository administration event'}</strong>
              <span title={event.actor_id}>{event.actor_kind === 'bot' ? `Bot: ${event.actor}` : event.actor || 'Deleted account'}</span>
              {#if event.issue_id && event.label_id}
                <span>Issue <code>{event.issue_id}</code> · Label <code>{event.label_id}</code></span>
              {/if}
            </div>
            <time datetime={event.occurred_at}>{date.format(new Date(event.occurred_at))}</time>
          </li>
        {/each}
      </ol>
    {/if}

    {#if offset > 0 || audit.next_offset !== null}
      <nav aria-label="Audit log pages">
        {#if offset > 0}
          <a href={`${auditHref}?offset=${Math.max(0, offset - 25)}`}>Newer events</a>
        {/if}
        {#if audit.next_offset !== null}
          <a href={`${auditHref}?offset=${audit.next_offset}`}>Older events</a>
        {/if}
      </nav>
    {/if}
  {/if}
</section>

<style>
  .audit { min-width: 0; padding-block: var(--space-4); }
  header { margin-bottom: var(--space-5); }
  h1 { margin: 0; color: var(--color-ink-1); font: 650 var(--type-title) var(--font-ui); }
  p { margin: var(--space-1) 0 0; color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .events, .notice { background: var(--color-surface-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-panel); }
  .notice { padding: var(--space-4); }
  .events { margin: 0; padding: 0; list-style: none; }
  li { display: flex; align-items: baseline; justify-content: space-between; flex-wrap: wrap; gap: var(--space-2) var(--space-4); padding: var(--space-3) var(--space-4); }
  li + li { border-top: var(--border-width) solid var(--color-line-2); }
  li div { display: grid; gap: var(--space-1); min-width: 0; overflow-wrap: anywhere; }
  strong { color: var(--color-ink-1); font: 650 var(--type-body) var(--font-ui); }
  span, time { color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
  nav { display: flex; flex-wrap: wrap; gap: var(--space-2); margin-top: var(--space-4); }
  a { display: inline-flex; min-height: 40px; align-items: center; padding-inline: var(--space-3); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-3); color: var(--color-ink-1); font: 600 var(--type-body) var(--font-ui); text-decoration: none; }
  a:hover { background: var(--color-surface-selected); }
</style>
