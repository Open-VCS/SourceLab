<script lang="ts">
  import { page } from '$app/state';
  import { fetchRepositoryByOwnerAndSlug, type Repository } from '$lib/api/repos';
  import { type ReportCategory, reportCategories, submitRepositoryReport } from '$lib/api/repository-reports';
  import { authState, initialiseAuth } from '$lib/auth.svelte';

  initialiseAuth();
  const owner = $derived(page.params.username ?? '');
  const slug = $derived(page.params.reponame ?? '');
  const repositoryHref = $derived(`/${encodeURIComponent(owner)}/${encodeURIComponent(slug)}`);
  const signInHref = $derived(`/sign-in?return_to=${encodeURIComponent(`${repositoryHref}/report`)}`);
  let repo = $state<Repository | null>(null);
  let loadError = $state('');
  let error = $state('');
  let category = $state<ReportCategory | ''>('');
  let reason = $state('');
  let submitting = $state(false);
  let sent = $state(false);
  const reasonLength = $derived(Array.from(reason.trim()).length);

  $effect(() => {
    if (!authState.isAuthenticated || !owner || !slug) return;
    let current = true;
    repo = null;
    category = '';
    reason = '';
    error = '';
    loadError = '';
    sent = false;
    submitting = false;
    void fetchRepositoryByOwnerAndSlug(owner, slug).then((item) => {
      if (current) repo = item;
    }).catch(() => {
      if (current) loadError = 'This repository is unavailable to your account.';
    });
    return () => { current = false; };
  });

  async function submit(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    if (!repo || !category || reasonLength < 10 || reasonLength > 2000 || submitting || sent) return;
    const id = repo.id;
    submitting = true;
    error = '';
    try {
      await submitRepositoryReport(id, category, reason.trim());
      if (repo?.id === id) {
        sent = true;
        reason = '';
      }
    } catch (cause: unknown) {
      if (repo?.id === id) error = cause instanceof Error ? cause.message : 'Could not submit the report.';
    } finally {
      if (repo?.id === id) submitting = false;
    }
  }
</script>

<svelte:head><title>Report repository · SourceLab</title></svelte:head>

<section class="report" aria-labelledby="report-title">
  <header>
    <a href={repositoryHref}>Back to repository</a>
    <h1 id="report-title">Report repository</h1>
    {#if repo}<p class="path">{repo.owner}/{repo.slug}</p>{/if}
  </header>
  {#if authState.status === 'loading'}
    <p role="status">Checking your session…</p>
  {:else if !authState.isAuthenticated}
    <p>You need to sign in to submit a report.</p>
    <a class="button" href={signInHref}>Sign in</a>
  {:else if loadError}
    <p role="alert">{loadError}</p>
  {:else if !repo}
    <p role="status">Loading repository…</p>
  {:else if sent}
    <div class="notice" role="status">
      <h2>Report submitted</h2>
      <p>Instance administrators can review your report. It was not sent to the repository owner.</p>
    </div>
    <a class="button" href={repositoryHref}>Return to repository</a>
  {:else}
    <p>Only instance administrators can review your report. Submitting it does not change or remove the repository.</p>
    <form onsubmit={submit}>
      <label>Category
        <select bind:value={category} disabled={submitting} required>
          <option value="">Select a category</option>
          {#each reportCategories as item (item.id)}<option value={item.id}>{item.label}</option>{/each}
        </select>
      </label>
      <label>Reason
        <textarea rows="7" maxlength="4000" bind:value={reason} disabled={submitting} aria-describedby="report-help"
          required placeholder="Describe what administrators should review."></textarea>
      </label>
      <p id="report-help">10 to 2,000 characters. Do not include passwords or other secrets. <span>{reasonLength.toLocaleString()} / 2,000</span></p>
      {#if error}<p role="alert" class="error">{error}</p>{/if}
      <footer>
        <a class="button" href={repositoryHref}>Cancel</a>
        <button class="button primary" type="submit" disabled={submitting || !category || reasonLength < 10 || reasonLength > 2000}>{submitting ? 'Submitting…' : 'Submit report'}</button>
      </footer>
    </form>
  {/if}
</section>

<style>
  .report { box-sizing: border-box; width: min(44rem, calc(100% - 2 * var(--space-4))); margin: var(--space-8) auto; padding: clamp(1rem, 3vw, 2rem); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-2); overflow-wrap: anywhere; }
  header { padding-bottom: var(--space-3); margin-bottom: var(--space-4); border-bottom: 1px solid var(--color-line-1); }
  h1 { margin: var(--space-2) 0; font: 700 var(--type-title) var(--font-ui); }
  h2 { margin: 0 0 var(--space-2); font: 650 var(--type-subheading) var(--font-ui); }
  p { color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .path { font-family: var(--font-mono); margin: 0; }
  header a { color: var(--color-signal-1); }
  form, label { display: grid; gap: var(--space-2); min-width: 0; }
  form { gap: var(--space-4); }
  label { color: var(--color-ink-1); font: 650 var(--type-body) var(--font-ui); }
  textarea, select, .button { box-sizing: border-box; min-width: 0; min-height: 40px; padding: var(--space-2) var(--space-3); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-1); font: var(--type-body) var(--font-ui); }
  textarea { resize: vertical; }
  #report-help { margin: 0; font: var(--type-meta) var(--font-ui); }
  #report-help span { white-space: nowrap; }
  footer { display: flex; flex-wrap: wrap; gap: var(--space-2); justify-content: flex-end; }
  .button { display: inline-flex; align-items: center; text-decoration: none; cursor: pointer; }
  .primary { background: var(--color-signal-1); color: var(--color-surface-1); border-color: var(--color-signal-1); font-weight: 650; }
  .button:disabled { cursor: not-allowed; opacity: .55; }
  .button:hover:not(:disabled) { border-color: var(--color-signal-1); }
  :is(a, button, select, textarea):focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: 2px; }
  .notice { margin-bottom: var(--space-3); }
  .error { color: var(--color-status-error); }
</style>
