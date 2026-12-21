<script lang="ts">
  import { listRunners, registerRunner, revokeRunner, windowsAttachments, windowsPipelineProtocol, type Runner } from '$lib/api/ci-runners';
  import RunnerJobs from './RunnerJobs.svelte';
  import { fetchBranchCatalog, type RepositoryBranch } from '$lib/api/lore';

  let { repoId, canIssue }: {repoId: string; canIssue: boolean} = $props();
  let rows = $state<Runner[]>([]);
  let branches = $state<RepositoryBranch[]>([]);
  let branch = $state('');
  let context = $state('');
  let pullRequests = $state(false);
  let windowsPipeline = $state(false);
  let windowsOutput = $state(false);
  let days = $state<number | undefined>(90);
  let token = $state('');
  let registered = $state<Runner>();
  let error = $state('');
  let loading = $state(true);
  let mutating = $state(false);
  let confirmID = $state('');
  let jobsID = $state('');
  let epoch = 0;
  const date = new Intl.DateTimeFormat(undefined, {dateStyle: 'medium'});
  const valid = $derived(Boolean(branch && /^[a-z0-9][a-z0-9._/-]{0,79}$/.test(context) &&
    !context.includes('//') && !context.endsWith('/') && days && Number.isInteger(days) && days >= 1 && days <= 365));

  $effect(() => {
    const repo = repoId;
    const enabled = canIssue;
    const controller = new AbortController();
    const version = ++epoch;
    rows = []; branches = []; branch = ''; token = ''; registered = undefined; confirmID = ''; jobsID = ''; pullRequests = false; windowsPipeline = false; windowsOutput = false; error = ''; loading = true; mutating = false;
    void Promise.all([listRunners(repo, controller.signal), enabled ? fetchBranchCatalog(repo) : Promise.resolve(undefined)])
      .then(([current, catalog]) => {
        if (epoch !== version) return;
        rows = current;
        branches = catalog?.branches.filter(({revision}) => /[1-9a-f]/i.test(revision)) ?? [];
        branch = branches.find(({id}) => id === catalog?.default_id)?.id ?? branches[0]?.id ?? '';
      })
      .catch((e: unknown) => { if (epoch === version) error = e instanceof Error ? e.message : 'Could not load runners.'; })
      .finally(() => { if (epoch === version) loading = false; });
    return () => { epoch++; controller.abort(); };
  });

  async function issue(event: SubmitEvent) {
    event.preventDefault();
    if (loading || mutating || !canIssue || !valid || !days) return;
    const version = epoch;
    const requestedHosted = windowsPipeline && windowsOutput;
    mutating = true; token = ''; error = ''; registered = undefined;
    try {
      const {token: secret, ...info} = await registerRunner({ repositoryId: repoId, branch, context, days, pullRequests, windowsPipeline, windowsOutput });
      if (version !== epoch) return;
      rows = [...rows, info]; registered = info; token = secret; context = ''; pullRequests = false; windowsPipeline = false; windowsOutput = false;
      if (requestedHosted && info.pipeline_output !== windowsAttachments) {
        error = 'The server registered this runner without hosted outputs. Revoke it and check the SourceLab version before registering it again.';
      }
    } catch (e) {
      if (version === epoch) error = e instanceof Error ? e.message : 'Could not register runner.';
    } finally {
      if (version === epoch) mutating = false;
    }
  }
  function resetMode() {
    windowsOutput = false;
  }
  async function revoke(id: string) {
    if (mutating || confirmID !== id) return;
    const version = epoch;
    mutating = true; error = '';
    try {
      await revokeRunner({ repositoryId: repoId, runnerId: id });
      if (epoch !== version) return;
      rows = rows.filter(row => row.id !== id);
      if (jobsID === id) jobsID = '';
      if (registered?.id === id) { token = ''; registered = undefined; }
      confirmID = '';
    } catch (e) {
      if (epoch === version) error = e instanceof Error ? e.message : 'Could not revoke runner.';
    } finally {
      if (epoch === version) mutating = false;
    }
  }
</script>

<section class="panel" aria-labelledby="pull-runners-title">
  <h2 id="pull-runners-title">SourceLab runners</h2>
  <p>Register a dedicated runner for this repository. It picks up jobs over HTTPS; no inbound port is needed.</p>
  {#if error}<p role="alert">{error}</p>{/if}
  {#if loading}<p role="status">Loading runners…</p>
  {:else}
    {#if !canIssue}<p>Runner registration requires an active managed Lore repository.</p>
    {:else if !branches.length}<p>No active branch with a revision is available.</p>
    {:else}
      <form onsubmit={issue}>
        <label>Runner mode <select bind:value={windowsPipeline} onchange={resetMode} disabled={mutating}>
          <option value={false}>Automatic branch jobs</option>
          <option value={true}>Manual Windows pipeline</option>
        </select></label>
        <label>Branch <select bind:value={branch} disabled={mutating}>{#each branches as item (item.id)}<option value={item.id}>{item.name}</option>{/each}</select></label>
        <label>Runner check context <input required maxlength="80" placeholder="ci/build" bind:value={context} disabled={mutating} /></label>
        <label>Expires in days <input type="number" required min="1" max="365" bind:value={days} disabled={mutating} /></label>
        {#if windowsPipeline}
          <label class="check"><input type="checkbox" bind:checked={windowsOutput} aria-describedby="hosted-windows-help" disabled={mutating} /> Host build logs and artifacts</label>
          <p id="hosted-windows-help" class="mode-help">{#if windowsOutput}Enable log and artifact publishing on the runner too. A successful job must provide a final log (64 KiB) and a TAR (4 MiB total). Repository administrators can access them for seven days.{:else}Off by default. Logs and artifacts stay on the runner.{/if}</p>
          <p class="mode-help">No jobs run on push. Open View jobs to queue a protected revision on your trusted Windows host. The plan can only name actions installed by its operator.</p>
        {:else}
        <label class="check"><input type="checkbox" bind:checked={pullRequests} disabled={mutating} /> Include pull requests targeting this branch</label>
        {#if pullRequests}<p class="warning">Use a dedicated runner prepared to build code from repository contributors. Builds use the saved source revision, not a simulated merge.</p>{/if}
        {/if}
        <button class="button button--primary" type="submit" disabled={!valid || mutating}>Register runner</button>
      </form>
    {/if}
    {#if token && registered}
      <div class="registration">
        <p>Copy this token into the private file set by <code>runner_token_file</code>. It is shown only once.</p>
        <code>{token}</code>
        <p>Repository ID: <code>{registered.repository_id}</code><br />Native repository ID: <code>{registered.native_repository_id}</code></p>
        <button class="button" type="button" onclick={() => { token = ''; registered = undefined; }}>Hide runner token</button>
      </div>
    {/if}
    {#if !rows.length}<p>No registered runners.</p>
    {:else}
      <ul>
        {#each rows as row (row.id)}
          <li><span><strong>{row.context}</strong> · {branches.find(b => b.id === row.branch_id)?.name ?? row.branch_id} · Expires {date.format(new Date(row.expires_at * 1000))}{#if row.pipeline_protocol === windowsPipelineProtocol} · Manual Windows pipeline{#if row.pipeline_output === windowsAttachments} · Hosted outputs{/if}{/if}{#if row.pull_requests} · Includes pull requests{/if}</span>
            <button class="button" type="button" aria-expanded={jobsID === row.id} onclick={() => { jobsID = jobsID === row.id ? '' : row.id; }}>{jobsID === row.id ? 'Hide jobs' : 'View jobs'}</button>
            {#if confirmID === row.id}
              <button class="button" type="button" disabled={mutating} onclick={() => { confirmID = ''; }}>Cancel</button>
              <button class="button button--danger" type="button" disabled={mutating} onclick={() => void revoke(row.id)}>Confirm runner revocation</button>
            {:else}
              <button class="button" type="button" disabled={mutating} onclick={() => { confirmID = row.id; }}>Revoke {row.context}</button>
            {/if}
            {#if jobsID === row.id}
              {#key row.id}<RunnerJobs {repoId} runnerId={row.id} hostedWindows={row.pipeline_output === windowsAttachments} windowsBranchId={canIssue && row.pipeline_protocol === windowsPipelineProtocol ? row.branch_id : undefined} />{/key}
            {/if}
          </li>
        {/each}
      </ul>
    {/if}
  {/if}
</section>

<style>
  .panel { margin-block-end: var(--space-3); padding: var(--space-3); min-width: 0; border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-1); }
  h2 { margin: 0; font: 650 var(--type-subheading) var(--font-ui); }
  p { margin-block: var(--space-2); color: var(--color-ink-2); }
  p[role='alert'] { color: var(--color-status-error); }
  form, li { display: flex; flex-wrap: wrap; gap: var(--space-2); align-items: end; }
  label { display: grid; gap: var(--space-1); min-width: 0; }
  input:not([type='checkbox']), select { min-width: 0; max-width: 100%; padding: var(--space-1) var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-2); color: var(--color-ink-1); font: var(--type-body) var(--font-ui); }
  .check { display: flex; align-items: center; }
  .mode-help { flex-basis: 100%; }
  .warning { font-size: var(--type-meta); }
  input[type='number'] { width: 6rem; }
  ul { margin: var(--space-3) 0 0; padding: 0; list-style: none; }
  li { border-block-start: var(--border-width) solid var(--color-line-1); padding-block-start: var(--space-3); align-items: center; }
  li > span { flex: 1 1 18rem; }
  li, .registration { margin-block-start: var(--space-2); overflow-wrap: anywhere; }
</style>
