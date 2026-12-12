<script lang="ts">
  import { page } from '$app/state';
  import { fetchRepositoryByOwnerAndSlug, type Repository } from '$lib/api/repos';
  import { submitRepositoryReport, type ReportCategory } from '$lib/api/repository-reports';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import ModerationReportForm from '$lib/components/ModerationReportForm.svelte';

  initialiseAuth();
  const owner = $derived(page.params.username ?? '');
  const slug = $derived(page.params.reponame ?? '');
  const repositoryHref = $derived(`/${encodeURIComponent(owner)}/${encodeURIComponent(slug)}`);
  const signInHref = $derived(`/sign-in?return_to=${encodeURIComponent(`${repositoryHref}/report`)}`);
  let repo = $state<Repository | null>(null);
  let loadError = $state('');

  $effect(() => {
    if (!authState.isAuthenticated || !owner || !slug) return;
    let current = true;
    repo = null;
    loadError = '';
    void fetchRepositoryByOwnerAndSlug(owner, slug).then((item) => {
      if (current) repo = item;
    }).catch(() => {
      if (current) loadError = 'This repository is unavailable to your account.';
    });
    return () => { current = false; };
  });

  async function submitReport(category: ReportCategory, reason: string) {
    if (!repo) throw new Error('This repository is unavailable to your account.');
    await submitRepositoryReport(repo.id, category, reason);
  }
</script>

<svelte:head><title>Report repository · VersionLab</title></svelte:head>

{#key repositoryHref}
  <ModerationReportForm targetType="repository" targetHref={repositoryHref}
    targetLabel={repo ? `${repo.owner}/${repo.slug}` : ''} {signInHref} {loadError} {submitReport} />
{/key}
