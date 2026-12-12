<script lang="ts">
  import { page } from '$app/state';
  import { resolve } from '$app/paths';
  import { fetchPersonalProfile, type PersonalProfile } from '$lib/api/personal-profile';
  import { submitProfileReport, type ReportCategory } from '$lib/api/repository-reports';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import ModerationReportForm from '$lib/components/ModerationReportForm.svelte';

  initialiseAuth();
  const username = $derived(page.params.username ?? '');
  const targetHref = $derived(resolve('/users/[username]/profile', { username }));
  const signInHref = $derived(`${resolve('/sign-in')}?${new URLSearchParams({ return_to: resolve('/users/[username]/profile/report', { username }) })}`);
  let profile = $state<PersonalProfile | null>(null);
  let loadError = $state('');

  $effect(() => {
    if (!authState.isAuthenticated || !username) return;
    let current = true;
    profile = null;
    loadError = '';
    void fetchPersonalProfile(username).then((item) => {
      if (!current) return;
      if (!item) loadError = 'This profile is unavailable.';
      else if (item.username === authState.user?.username) loadError = 'You cannot report your own profile.';
      else profile = item;
    }).catch(() => {
      if (current) loadError = 'Could not load this profile.';
    });
    return () => { current = false; };
  });

  async function submitReport(category: ReportCategory, reason: string) {
    if (!profile) throw new Error('This profile is unavailable.');
    await submitProfileReport(profile.username, category, reason);
  }
</script>

<svelte:head>
  <title>Report profile · VersionLab</title>
  <meta name="robots" content="noindex" />
</svelte:head>

{#key username}
  <ModerationReportForm targetType="profile" {targetHref}
    targetLabel={profile ? `@${profile.username}` : ''} {signInHref} {loadError} {submitReport} />
{/key}
