<script lang="ts">
  import { feedback } from '$lib/feedback';
import { page } from '$app/state';
import { untrack } from 'svelte';
import {
  fetchBranchCatalog,
  fetchHistory,
  fetchReadme,
  fetchRepositoryBranches,
  waitForBranchUpdate,
  type RepositoryBranch,
  fetchRepositoryStar,
  fetchTree,
  type HistoryEntry,
  type ReadmeResponse,
  type TreeResponse,
} from '$lib/api/lore';
import { ReadTimeoutError } from '$lib/api/read-deadline';
import { RequestStatusError } from '$lib/api/request';
import type { Repository } from '$lib/api/repos';
import { setWorkStar } from '$lib/api/work';
import { authState, initialiseAuth } from '$lib/auth.svelte';
import RepositoryAvatar from '$lib/components/RepositoryAvatar.svelte';
import Icon from '$lib/components/Icon.svelte';
import { instanceInfo } from '$lib/instance-info.svelte';
import MarkdownView from '$lib/components/MarkdownView.svelte';

import { recordViewedWork } from '$lib/dashboard/record-work-visit';
import CodeDropdown from './CodeDropdown.svelte';
import RepositoryBrowser from './RepositoryBrowser.svelte';
import RepositoryLanguages from './RepositoryLanguages.svelte';
import RepositoryPulls from './RepositoryPulls.svelte';
import RepositoryOverview from './RepositoryOverview.svelte';
import RepositoryReleasesSummary from './RepositoryReleasesSummary.svelte';
import RepositoryPackagesSummary from './RepositoryPackagesSummary.svelte';
import RepositoryProperties from './RepositoryProperties.svelte';
import RepositoryWatch from '$lib/components/RepositoryWatch.svelte';

import { useRepositoryWorkspace } from '$lib/repositories/workspace.svelte';
import { publicCodeBranch, supportsSharedPublicCode } from '$lib/repositories/public-code';

initialiseAuth();
const workspace = useRepositoryWorkspace();

const username = $derived(page.params.username);
const reponame = $derived(page.params.reponame);
const revision = $derived(page.url.searchParams.get('revision') ?? undefined);
const selectedBranch = $derived.by(() => {
  const branch = page.url.searchParams.get('branch');
  return branch && /^[a-f0-9]{32}$/i.test(branch) ? branch.toLowerCase() : branch || null;
});
const showingFile = $derived(page.url.searchParams.has('file'));
const showingPulls = $derived(page.url.searchParams.get('view') === 'pulls');
let loading = $state(true);
let error = $state<string | null>(null);
let lookupTimedOut = $state(false);
let repository = $state<Repository | null>(null);
let latestCommit = $state<HistoryEntry | null>(null);
let historyTotal = $state<number | null>(null);
let recentContributors = $state<string[]>([]);
let readme = $state<ReadmeResponse | null>(null);
let directory = $state<{ scope: string; path: string; revision?: string } | null>(null);
let folderReadme = $state<{ key: string; value?: ReadmeResponse; failed?: boolean; tooLarge?: boolean } | null>(null);
let license = $state<{ path: string; revision: string }>();
let canEditAbout = $state(false);
let canWrite = $state(false);
let fileSelected = $state(false);
let languageSource = $state<{ key: string; revision: string | null } | null>(null);
let branches = $state<Awaited<ReturnType<typeof fetchRepositoryBranches>>['branches']>([]);
let branchStatus = $state<'loading' | 'ready' | 'error'>('loading');
let branchPushUpdates = $state(false);
const codeBranch = $derived(showingPulls ? undefined : publicCodeBranch(repository, revision, selectedBranch));
const invalidPublicBranch = $derived(!showingPulls && supportsSharedPublicCode(repository, revision) && !codeBranch);
const sharedCatalogScope = $derived(codeBranch ? JSON.stringify([repository?.id, codeBranch]) : undefined);
let sharedCatalog = $state<{ scope: string; unborn: boolean }>();
let sharedCodeFailure = $state<{ scope: string; message: string; retryable: boolean }>();
let retrySharedCode = $state<(() => void) | undefined>();
const sharedCodeReady = $derived(!sharedCatalogScope || sharedCatalog?.scope === sharedCatalogScope);
const visibleSharedFailure = $derived(sharedCodeFailure?.scope === sharedCatalogScope ? sharedCodeFailure : undefined);
const codeViewKey = $derived(JSON.stringify([repository?.id, selectedBranch, revision, showingPulls]));
const activeDirectory = $derived(directory?.scope === codeViewKey ? directory : null);
const directoryReadmeKey = $derived(activeDirectory?.path && activeDirectory.revision
  ? JSON.stringify([activeDirectory.scope, activeDirectory.path, activeDirectory.revision]) : null);
const currentFolderReadme = $derived(folderReadme?.key === directoryReadmeKey ? folderReadme : null);
const visibleReadme = $derived(sharedCodeReady ? (activeDirectory?.path === '' ? readme : currentFolderReadme?.value) : null);
let defaultTip = $state<{ repositoryId: string; revision: string }>();
const selectedTip = $derived(branches.find((branch) => branch.id === selectedBranch));
const liveRevision = $derived(revision ? undefined : selectedBranch
  ? selectedTip?.revision
  : defaultTip?.repositoryId === repository?.id ? defaultTip?.revision : undefined);
const contentRevision = $derived(revision ?? liveRevision);
const sharedUnborn = $derived(sharedCatalog?.scope === sharedCatalogScope && sharedCatalog?.unborn === true);
const branchUnavailable = $derived(invalidPublicBranch || !revision && selectedBranch !== null && !selectedTip && !sharedUnborn && branchStatus !== 'loading');
const branchLoading = $derived(!invalidPublicBranch && !revision && selectedBranch !== null && !selectedTip && !sharedUnborn && branchStatus === 'loading');
let lastContentScope: string | undefined;
const tipIntervalMs = 15_000;
let directoryRefresh = $state(0);
let sidebarFailures = $state({ history: false, readme: false });
let sidebarRetry = $state<{ revision: string } | null>(null);
let sidebarPending = false;
let rootReadmeTooLarge = $state(false);
let lastSidebarPin: string | undefined;
const contentWarning = $derived([
  sidebarFailures.history ? 'Repository history could not be loaded.' : '',
  (activeDirectory?.path === '' && sidebarFailures.readme) || currentFolderReadme?.failed
    ? (activeDirectory?.path === '' && rootReadmeTooLarge) || currentFolderReadme?.tooLarge
      ? 'README is too large for an automatic preview. Open it from the file list to download the original.'
      : 'README could not be loaded.'
    : '',
].filter(Boolean).join(' '));
let star = $state<Awaited<ReturnType<typeof fetchRepositoryStar>> | null>(null);
let starPending = $state(false);
let starError = $state(false);
let branchMenuOpen = $state(false);
let branchMenu = $state<HTMLDetailsElement>();

const repositoryHref = $derived(`/${encodeURIComponent(repository?.owner ?? username ?? '')}/${encodeURIComponent(repository?.slug ?? reponame ?? '')}`);
const historyPin = $derived(revision ?? (selectedBranch ? liveRevision : undefined));
const commitsHref = $derived.by(() => {
  const query = new URLSearchParams();
  if (codeBranch && selectedBranch) query.set('branch', selectedBranch);
  else if (historyPin) query.set('revision', historyPin);
  return repositoryHref + '/commits' + (query.size ? '?' + query.toString() : '');
});

const isArchived = $derived(repository?.archived === true);
const formatCount = new Intl.NumberFormat();
const branchLabel = $derived(
  (!revision ? selectedTip?.name : undefined) ?? branches.find((branch) => revision && branch.revision === revision && (!selectedBranch || branch.id === selectedBranch))?.name
    ?? (revision ? revision.slice(0, 8) : branches.find((branch) => branch.current || branch.revision === latestCommit?.revision)?.name ?? 'Current revision'),
);

type PendingRootTree = {
  repository: Repository | null;
  scope: string;
  actor: string | undefined;
  ref: string | undefined;
  codeBranch: string | undefined;
  response: Promise<TreeResponse>;
};
let pendingRootTree: PendingRootTree | undefined;
let pendingOverviewRead = false;

function isDefaultOverview(): boolean {
  return !showingPulls && !selectedBranch && !revision &&
    !page.url.searchParams.get('path') && !page.url.searchParams.get('file');
}

// The file list and About's license link consume the same root listing. Share
// only the matching in-flight request, not a cached live tip or a failed read.
function loadRootTree(repoId: string, ref: string | undefined, readScope?: string): Promise<TreeResponse> {
  const target = repository;
  const scope = codeViewKey;
  const actor = authState.user?.id;
  const pending = pendingRootTree;
  if (pending && pending.repository === target && pending.scope === scope &&
      pending.actor === actor && pending.ref === ref && pending.codeBranch === readScope) {
    return pending.response;
  }
  // Mark only the initial default Code overview read. The same root loader
  // also runs for refreshes, license lookup and branch navigation.
  const webOverview = pendingOverviewRead && untrack(isDefaultOverview);
  if (webOverview) pendingOverviewRead = false;
  const response = readScope ? fetchTree(repoId, undefined, ref, { webOverview, codeBranch: readScope })
    : webOverview ? fetchTree(repoId, undefined, ref, { webOverview: true })
    : fetchTree(repoId, undefined, ref);
  const request = { repository: target, scope, actor, ref, codeBranch: readScope, response };
  pendingRootTree = request;
  function complete(tree?: TreeResponse) {
    if (pendingRootTree !== request) return;
    pendingRootTree = undefined;
    if (repository !== target || target?.id !== repoId || codeViewKey !== scope || authState.user?.id !== actor) return;
    license = undefined;
    if (!tree) return;
    const order = ['license', 'licence', 'copying', 'unlicense'];
    for (const name of order) {
      const result = tree.entries.find((entry) => entry.kind === 'file'
        && !entry.path.includes('/')
        && [name, `${name}.md`, `${name}.txt`, `${name}.rst`].includes(entry.path.toLowerCase()));
      if (result) {
        license = { path: result.path, revision: tree.verified_revision ?? tree.revision };
        break;
      }
    }
  }
  void response.then(complete, () => complete());
  return response;
}

$effect(() => {
  if (authState.status === 'loading' || !username || !reponame) return;
  const signedIn = authState.isAuthenticated;
  let current = true;
  loading = true;
  error = null;
  lookupTimedOut = false;
  repository = null;
  branches = [];
  branchPushUpdates = false;
  defaultTip = undefined;
  branchStatus = 'loading';
  star = null;
  starError = false;
  starPending = false;
  canEditAbout = false;
  canWrite = false;
  workspace.repository(username, reponame)
    .then(async (data) => {
      if (!current) return;
      if (signedIn) {
        recordViewedWork('repository', data.id);
        void workspace.permissions(data.id).then((result) => {
          if (current) {
            canEditAbout = result.can_admin;
            canWrite = result.can_write && result.pulls_enabled && !result.archived;
          }
        }).catch(() => { /* Keep unknown write controls hidden. */ });
      }
      void fetchRepositoryStar(data.id).then((result) => {
        if (current) star = result;
      }).catch(() => { /* Do not present unknown star counts. */ });
      pendingOverviewRead = isDefaultOverview();
      repository = data;
    })
    .catch((cause: unknown) => {
      if (!current) return;
      lookupTimedOut = cause instanceof ReadTimeoutError;
      error = cause instanceof Error ? cause.message : 'Failed to load repository';
    })
    .finally(() => {
      if (current) loading = false;
    });
  return () => { current = false; };
});

// Native actions, historical revisions, and unmanaged servers preserve their
// caller-authorized branch listing. The public Code view uses only its cohort.
$effect(() => {
  if (repository?.provisioning_state !== 'active' || codeBranch || invalidPublicBranch || (showingPulls && !canWrite)) return;
  const repoId = repository.id;
  let current = true;
  branchStatus = 'loading';
  void fetchRepositoryBranches(repoId).then((result) => {
    if (!current) return;
    branches = result.branches;
    branchPushUpdates = result.push_updates === true;
    branchStatus = 'ready';
  }).catch(() => { if (current) branchStatus = 'error'; });
  return () => { current = false; };
});

$effect(() => {
  if (repository?.provisioning_state !== 'active' || showingPulls || branchUnavailable || branchLoading || !sharedCodeReady) {
    languageSource = null;
    lastSidebarPin = undefined;
    return;
  }
  const repoId = repository.id;
  const ref = contentRevision;
  const scope = codeViewKey;
  const retry = sidebarRetry;
  const pin = JSON.stringify([scope, ref]);
  const newPin = pin !== lastSidebarPin;
  lastSidebarPin = pin;
  const failures = newPin ? { history: false, readme: false } : untrack(() => sidebarFailures);
  if (newPin) sidebarFailures = failures;
  let current = true;
  if (scope !== lastContentScope || (codeBranch && newPin)) {
    lastContentScope = scope;
    latestCommit = null;
    historyTotal = null;
    recentContributors = [];
    readme = null;
    license = undefined;
    fileSelected = false;
  }
  if (newPin) void loadRootTree(repoId, ref, codeBranch);
  const loadHistory = newPin || failures.history;
  const loadReadme = newPin || failures.readme;
  if (!loadHistory && !loadReadme) return;
  sidebarPending = true;
  const requestPin = newPin ? ref : retry?.revision ?? ref;
  const historyRequest = loadHistory
    ? codeBranch ? fetchHistory(repoId, 20, requestPin, codeBranch) : fetchHistory(repoId, 20, requestPin)
    : undefined;
  const readmeRequest = loadReadme
    ? codeBranch ? fetchReadme(repoId, requestPin, { codeBranch }) : fetchReadme(repoId, requestPin)
    : undefined;
  void Promise.allSettled([historyRequest, readmeRequest]).then(([historyResult, readmeResult]) => {
    if (!current) return;
    sidebarPending = false;
    if (historyResult.status === 'fulfilled' && historyResult.value) {
      latestCommit = historyResult.value.entries[0] ?? null;
      historyTotal = historyResult.value.total ?? historyResult.value.entries.length;
      const authors = historyResult.value.entries.slice(0, 20)
        .map((entry) => entry.author?.trim()).filter((name): name is string => Boolean(name));
      recentContributors = [...new Set(authors)].slice(0, 5);
    }
    const missingReadme = readmeResult.status === 'rejected' && isExpectedReadmeAbsence(readmeResult.reason);
    if (readmeResult.status === 'fulfilled' && readmeResult.value) readme = readmeResult.value;
    else if (missingReadme) readme = null;
    rootReadmeTooLarge = readmeResult.status === 'rejected' &&
      readmeResult.reason instanceof RequestStatusError && readmeResult.reason.status === 413;
    sidebarFailures = {
      history: historyResult.status === 'rejected',
      readme: readmeResult.status === 'rejected' && !missingReadme,
    };
  });
  return () => {
    current = false;
    sidebarPending = false;
  };
});

// A folder README belongs to the exact revision of its displayed tree.
$effect(() => {
  const repoId = repository?.id;
  const key = directoryReadmeKey;
  const path = activeDirectory?.path;
  const pin = activeDirectory?.revision;
  if (!repoId || !key || !path || !pin) return;
  const abort = new AbortController();
  const options = { path, signal: abort.signal };
  void fetchReadme(repoId, pin, codeBranch ? { ...options, codeBranch } : options).then((value) => {
    if (abort.signal.aborted) return;
    if (!value.path.startsWith(`${path}/`) || value.path.lastIndexOf('/') !== path.length || value.revision !== pin) {
      throw new Error('README did not match the requested folder and revision.');
    }
    folderReadme = { key, value };
  }).catch((cause: unknown) => {
    if (!abort.signal.aborted) folderReadme = { key, failed: !isExpectedReadmeAbsence(cause),
      tooLarge: cause instanceof RequestStatusError && cause.status === 413 };
  });
  return () => abort.abort();
});

// The periodic native catalog stays as a fallback for absent, overloaded, or
// missed push hints. Only verified changes to the visible tip read new content.
$effect(() => {
  const sharedBranch = codeBranch;
  const sharedScope = sharedCatalogScope;
  const fileView = showingFile;
  if (repository?.provisioning_state !== 'active' || showingPulls || revision || invalidPublicBranch || (fileView && !sharedBranch)) return;
  const repoId = repository.id;
  const branchId = selectedBranch;
  const signedIn = authState.isAuthenticated;
  let watchPushes = !sharedBranch && branchPushUpdates && signedIn && !fileView;
  const lifecycle = new AbortController();
  let timer: ReturnType<typeof setTimeout> | undefined;
  let watchTimer: ReturnType<typeof setTimeout> | undefined;
  let watch: AbortController | undefined;
  let running = false;
  let nativeDefault = '';
  let sharedWake: { before?: string; remaining: number } | undefined;
  let cursor = '';
  let appliedUpdates = 0;
  let verifyCatalogUntil = 0;
  function stillViewing() {
    const actual = new URLSearchParams(window.location.search);
    const actualBranch = actual.get('branch') || null;
    const sameBranch = actualBranch === branchId || !!sharedBranch && actualBranch?.toLowerCase() === branchId;
    return !lifecycle.signal.aborted && !document.hidden &&
      !actual.has('revision') && actual.has('file') === fileView && sameBranch &&
      actual.get('view') !== 'pulls';
  }
  function applyTip(list: RepositoryBranch[], tip?: RepositoryBranch) {
    const visibleTip = untrack(() => languageSource?.key === codeViewKey ? languageSource.revision : null);
    const oldTip = untrack(() => liveRevision);
    branches = list;
    branchStatus = 'ready';
    if (!tip) return;
    const previousTip = oldTip ?? visibleTip ?? untrack(() => latestCommit?.revision);
    if (!branchId && tip.revision !== previousTip) {
      defaultTip = { repositoryId: repoId, revision: tip.revision };
    }
    if (oldTip === tip.revision && visibleTip !== tip.revision) directoryRefresh++;
    // Retry only unavailable sidebar reads, using the very same branch pin.
    if (tip.revision === previousTip && !sidebarPending &&
        untrack(() => sidebarFailures.history || sidebarFailures.readme)) sidebarRetry = { revision: tip.revision };
  }
  function schedule() {
    if (fileView || (sharedBranch && !signedIn) || !stillViewing()) return;
    let delay = tipIntervalMs;
    if (sharedWake && sharedWake.remaining > 0) {
      sharedWake.remaining--;
      delay = 1_000;
    }
    timer = setTimeout(() => void refresh(), delay);
  }
  async function refresh() {
    clearTimeout(timer);
    if (running || !stillViewing()) return;
    running = true;
    const started = appliedUpdates;
    try {
      const signal = AbortSignal.any([lifecycle.signal, AbortSignal.timeout(10_000)]);
      // Ordinary fallback reads keep their original cost. Reconcile a
      // possibly lagging catalog only while it overlaps a verified push.
      const branch = !sharedBranch && performance.now() < verifyCatalogUntil ? branchId ?? nativeDefault : '';
      const catalog = sharedBranch ? await fetchBranchCatalog(repoId, branch, signal, sharedBranch)
        : await fetchBranchCatalog(repoId, branch, signal);
      // An earlier catalog cannot overwrite a more recent exact native wake.
      if (!stillViewing() || started !== appliedUpdates) return;
      if (catalog.default_id !== nativeDefault) {
        nativeDefault = catalog.default_id;
        if (!branchId) {
          cursor = '';
          watch?.abort();
        }
      }
      const tip = catalog.branches.find((row) => row.id === (branchId ?? nativeDefault));
      if (sharedScope) {
        const first = untrack(() => sharedCatalog?.scope !== sharedScope);
        sharedCatalog = { scope: sharedScope, unborn: catalog.unborn === true };
        if (catalog.unborn) defaultTip = undefined;
        sharedCodeFailure = undefined;
        if (first) watchPushes = catalog.push_updates === true && signedIn && !fileView;
        if (sharedWake && (tip?.revision !== sharedWake.before || sharedWake.remaining === 0)) sharedWake = undefined;
      }
      applyTip(catalog.branches, tip);
      schedulePush();
    } catch (cause) {
      const accessLost = cause instanceof RequestStatusError && [401, 403, 404, 410].includes(cause.status);
      if (sharedScope && stillViewing() && (accessLost || untrack(() => sharedCatalog?.scope !== sharedScope))) {
        if (accessLost) {
          sharedCatalog = undefined;
          branches = [];
          defaultTip = undefined;
          pendingRootTree = undefined;
          latestCommit = null;
          historyTotal = null;
          recentContributors = [];
          directory = null;
          readme = null;
          folderReadme = null;
          license = undefined;
          languageSource = null;
          watchPushes = false;
          watch?.abort();
        }
        const retryable = !(cause instanceof RequestStatusError) || cause.status === 409 || cause.status === 429 || cause.status >= 500;
        sharedCodeFailure = { scope: sharedScope, retryable,
          message: cause instanceof Error ? cause.message : 'Public repository content is unavailable. Try again shortly.' };
      }
      // For an already-open directory keep the last verified display on a transient failure.
    }
    finally { running = false; schedule(); }
  }
  function schedulePush(delay = 1_000) {
    if (!watchPushes || watch || (!branchId && !nativeDefault) || !stillViewing()) return;
    clearTimeout(watchTimer);
    watchTimer = setTimeout(() => void receivePush(), delay);
  }
  async function receivePush() {
    if (watch || !stillViewing()) return;
    const id = branchId ?? nativeDefault;
    if (!id) return;
    const operation = new AbortController();
    watch = operation;
    let retryDelay = 1_000;
    try {
      const signal = AbortSignal.any([lifecycle.signal, operation.signal, AbortSignal.timeout(12_000)]);
      const update = await waitForBranchUpdate(repoId, id, cursor, signal);
      if (signal.aborted || !stillViewing() || id !== (branchId ?? nativeDefault)) return;
      if (update.kind === 'unavailable') {
        if (sharedBranch) watchPushes = false;
        else branchPushUpdates = false;
        return;
      }
      if (update.kind === 'busy') retryDelay = tipIntervalMs;
      if (update.kind !== 'update' || update.branch.id !== id) return;
      cursor = update.cursor;
      appliedUpdates++;
      if (sharedBranch) {
        // A signed-in hint can describe a different native view. Use it only
        // to re-read the shared catalog, with bounded catch-up for warm-up.
        sharedWake = { before: untrack(() => liveRevision), remaining: 2 };
        void refresh();
        return;
      }
      verifyCatalogUntil = performance.now() + 2 * tipIntervalMs;
      const current = untrack(() => branches);
      const updated = { ...update.branch, current: current.find((row) => row.id === id)?.current ?? false };
      applyTip(current.some((row) => row.id === id)
        ? current.map((row) => row.id === id ? updated : row)
        : [...current, updated], updated);
    } catch { /* The original catalog politely recovers when the bridge is down. */ }
    finally {
      watch = undefined;
      schedulePush(retryDelay);
    }
  }
  function wake() {
    if (document.hidden) {
      clearTimeout(timer);
      clearTimeout(watchTimer);
      watch?.abort();
    } else if (!sharedBranch || signedIn && !fileView || !untrack(() => sharedCodeReady)) {
      void refresh();
      schedulePush(0);
    }
  }
  document.addEventListener('visibilitychange', wake);
  if (sharedScope) {
    sharedCatalog = undefined;
    sharedCodeFailure = undefined;
    retrySharedCode = () => {
      sharedCodeFailure = undefined;
      void refresh();
    };
    untrack(() => void refresh());
  // A selected private branch already has its native ID from the picker.
  } else if (watchPushes && !branchId) untrack(() => void refresh());
  else {
    schedule();
    schedulePush(0);
  }
  return () => {
    if (sharedScope) retrySharedCode = undefined;
    lifecycle.abort();
    watch?.abort();
    clearTimeout(timer);
    clearTimeout(watchTimer);
    document.removeEventListener('visibilitychange', wake);
  };
});

const isExpectedReadmeAbsence = (cause: unknown): boolean =>
  cause instanceof RequestStatusError && cause.status === 404;

function dismissBranchMenu(event: PointerEvent): void {
  if (branchMenuOpen && event.target instanceof Node && !branchMenu?.contains(event.target))
    branchMenuOpen = false;
}

function dismissBranchMenuByKey(event: KeyboardEvent): void {
  if (event.key !== 'Escape' || !branchMenuOpen) return;
  branchMenuOpen = false;
  branchMenu?.querySelector('summary')?.focus();
}

function branchHref(branch: { id: string }): string {
  return `${repositoryHref}?${new URLSearchParams({ branch: branch.id })}`;
}

function fileHref(path: string, pinnedRevision = revision): string {
  const params = new URLSearchParams({ file: path });
  if (path.includes('/')) params.set('path', path.slice(0, path.lastIndexOf('/')));
  if (pinnedRevision) params.set('revision', pinnedRevision);
  if (selectedBranch) params.set('branch', selectedBranch);
  return `${repositoryHref}?${params}`;
}

async function toggleStar(): Promise<void> {
  if (!repository || !star || starPending) return;
  const repoId = repository.id;
  const enabled = !star.starred;
  starPending = true;
  starError = false;
  try {
    await setWorkStar(repoId, enabled);
    const refreshed = await fetchRepositoryStar(repoId).catch(() => ({
      starred: enabled, count: Math.max(0, (star?.count ?? 0) + (enabled ? 1 : -1)),
    }));
    if (repository?.id === repoId) star = refreshed;
  } catch {
    if (repository?.id === repoId) starError = true;
  } finally {
    if (repository?.id === repoId) starPending = false;
  }
}
</script>

<svelte:window onpointerdown={dismissBranchMenu} onkeydown={dismissBranchMenuByKey} />

<svelte:head>
  <title>{username}/{reponame} — SourceLab</title>
</svelte:head>

{#if authState.sessionCheckTimedOut}
  <div class="session-warning" role="status">
    <span>SourceLab couldn’t check your session. Signed-in controls may be unavailable.</span>
    <button class="star-button" type="button" onclick={() => window.location.reload()}>Retry session check</button>
  </div>
{/if}

{#if authState.status === 'loading' || loading}
  <div class="repo-loading" role="status">Loading repository…</div>
{:else if error}
  <div class="repo-error" role="alert">
    <h1>{lookupTimedOut ? 'Repository lookup timed out' : 'Repository not found'}</h1>
    <p>{error}</p>
    {#if lookupTimedOut}
      <button class="star-button" type="button" onclick={() => window.location.reload()}>Try again</button>
    {/if}
    <a href="/dashboard">Back to dashboard</a>
  </div>
{:else if repository}
  <section aria-labelledby="repo-title">
      <header class="repo-header">
        <div class="project-title">
          <div class="project-avatar repository-avatar-surface" aria-hidden="true"><RepositoryAvatar slug={repository.slug} repositoryId={repository.id} version={repository.icon_version} /></div>
          <div class="project-title-text">
            <h1 id="repo-title">{repository.slug}</h1>
            <span class="visibility">{repository.visibility}</span>
          </div>
        </div>
        {#if star && authState.isAuthenticated}
          <div class="star-area">
            <button class="star-button" type="button" use:feedback={star.starred} aria-label={star.starred ? 'Unstar repository' : 'Star repository'} aria-pressed={star.starred} disabled={starPending} onclick={toggleStar}>
              <Icon name="star" /> {star.starred ? 'Starred' : 'Star'}
              <span class="star-count" use:feedback={star.count} aria-live="polite">{formatCount.format(star.count)}</span>
            </button>
            {#if starError}<span class="star-error" role="alert">Could not update star.</span>{/if}
          </div>
        {/if}
      </header>

      {#if isArchived}
        <p class="repo-notice"><strong>This repository is archived.</strong> It remains readable, but new changes are rejected until an administrator unarchives it.</p>
      {/if}

      <div class="repo-layout">
        <div class="repo-main">
          {#if contentWarning}
            <div class="repo-notice" role="alert">{contentWarning}</div>
          {/if}

          {#if showingPulls}
            {#if repository.pulls_enabled}
              {#key repository.id}
                <RepositoryPulls repoId={repository.id} {repositoryHref}
                  canCreate={canWrite && authState.isAuthenticated && !isArchived && repository.provisioning_state === 'active'}
                  {branchStatus} branchTips={branches.map((branch) => branch.revision)} />
              {/key}
            {:else}
              <section class="repo-availability"><h2>Pull requests</h2><p>Pull requests are disabled for this repository.</p></section>
            {/if}
          {:else if repository.provisioning_state === 'active'}
            {#if !sharedCodeReady}
              {#if visibleSharedFailure}
                <section class="repo-availability" role="alert">
                  <h2>Public Code unavailable</h2>
                  <p>{visibleSharedFailure.message}</p>
                  {#if visibleSharedFailure.retryable}<button class="button button--secondary" type="button" onclick={retrySharedCode}>Retry</button>{/if}
                </section>
              {:else}
                <p class="repo-notice" role="status">Loading public Code…</p>
              {/if}
            {:else if branchLoading}
              <p class="repo-notice" role="status">Loading branch…</p>
            {:else if branchUnavailable}
              <p class="repo-notice" role="alert">This branch is unavailable. <a href={repositoryHref}>Browse the current branch</a>.</p>
            {:else}
              {#key codeViewKey}
              <RepositoryBrowser
                repoId={repository.id}
                repoSlug={repository.slug}
                {repositoryHref}
                commitsHref={commitsHref}
                {latestCommit}
                {revision}
                {liveRevision}
                {codeBranch}
                {directoryRefresh}
                {loadRootTree}
                branch={selectedBranch}
                locationHref={`${page.url.pathname}${page.url.search}`}
                onFileSelection={(selected) => fileSelected = selected}
                onDirectorySelection={(path, revision) => directory = path === null ? null : { scope: codeViewKey, path, revision }}
                onVerifiedRevision={(hash) => languageSource = { key: codeViewKey, revision: hash }}
              >
                {#snippet reference()}
                  {#if branches.length > 0 || revision}
                    <details class="branch-picker" bind:this={branchMenu} bind:open={branchMenuOpen}>
                      <summary class="revision-control"><Icon name="branch" /> {branchLabel} <Icon name="chevron-down" /></summary>
                      <div class="branch-menu overlay-glass">
                        <a href={repositoryHref} aria-current={!revision && !selectedBranch ? 'true' : undefined} onclick={() => { branchMenuOpen = false; }}>Current revision</a>
                        {#each branches as branch (branch.id)}
                          <a href={branchHref(branch)} aria-current={selectedBranch === branch.id ? 'true' : undefined} onclick={() => { branchMenuOpen = false; }}>
                            <strong>{branch.name}</strong><small>{branch.category || branch.revision.slice(0, 8)}</small>
                          </a>
                        {/each}
                        <a class="all-branches" href={`${repositoryHref}/branches`}>View all branches</a>
                      </div>
                    </details>
                  {:else}
                    <span class="current-reference"><Icon name="branch" /> Current revision</span>
                  {/if}
                {/snippet}
                {#snippet actions()}
                  {#if repository?.template_available && authState.isAuthenticated && instanceInfo.canCreateRepository}
                    <a class="button button--secondary" href={`/repositories/new?${new URLSearchParams({ template: repository.id })}`}>Use template</a>
                  {/if}
                  <CodeDropdown loreRemoteUrl={repository?.lore_remote_url ?? null} />
                {/snippet}
              </RepositoryBrowser>
              {/key}
            {/if}

            {#if visibleReadme && !fileSelected && !branchUnavailable}
              <section class="readme" aria-labelledby="readme-heading">
                <header>
                  <h2 id="readme-heading"><Icon name="file-text" /> {visibleReadme.path.split('/').at(-1) ?? visibleReadme.path}</h2>
                  <a href={fileHref(visibleReadme.path, visibleReadme.revision || revision)} aria-label={`Open ${visibleReadme.path}`}>Open file</a>
                </header>
                <div class="readme__content"><MarkdownView source={visibleReadme.content} repository={{
                  repositoryHref, repositoryId: repository.id, path: visibleReadme.path, revision: visibleReadme.revision || revision, branch: selectedBranch, codeBranch,
                }} /></div>
              </section>
            {/if}
          {:else}
            <section class="repo-availability" role="status">
              <h2>{repository.provisioning_state === 'failed' ? 'Repository unavailable' : 'Repository pending'}</h2>
              <p>{repository.provisioning_state === 'failed' ? 'Lore content is unavailable because repository provisioning failed.' : 'Lore content will be available after repository setup is active.'}</p>
            </section>
          {/if}
        </div>

        <RepositoryOverview
          {repository}
          {repositoryHref}
          {commitsHref}
          {historyTotal}
          {recentContributors}
          branchCount={branches.length}
          readmeHref={!showingPulls ? (visibleReadme ? '#readme-heading' : fileSelected && readme ? fileHref(readme.path, readme.revision || revision) : undefined) : undefined}
          licensePath={license && !showingPulls ? license.path : undefined}
          licenseHref={license && !showingPulls ? fileHref(license.path, license.revision) : undefined}
          canEdit={canEditAbout}
          canReport={authState.isAuthenticated && repository.provisioning_state === 'active'}
          starCount={star?.count}
        >
          {#if repository.provisioning_state === 'active'}
            <RepositoryWatch repoId={repository.id} />
          {/if}
          <RepositoryProperties repoId={repository.id} {repositoryHref} canEdit={canEditAbout} />
          <RepositoryReleasesSummary repositoryId={repository.id} {repositoryHref} archived={repository.archived} />
          <RepositoryPackagesSummary repositoryId={repository.id} {repositoryHref} archived={repository.archived} />
          {#if sharedCodeReady && !showingPulls && repository.provisioning_state === 'active' && languageSource?.key === codeViewKey}
            {#key `${codeViewKey}:${languageSource.revision ?? ''}`}
              <RepositoryLanguages repoId={repository.id} revision={languageSource.revision} {codeBranch} />
            {/key}
          {/if}
        </RepositoryOverview>
      </div>
  </section>
{/if}

<style>
  .repo-header, .project-title, .project-title-text { display: flex; align-items: center; gap: var(--space-3); min-width: 0; }
  .repo-header { justify-content: space-between; flex-wrap: wrap; margin: var(--space-5) 0; }
  .project-title-text { flex-wrap: wrap; gap: var(--space-2); }
  .project-avatar { display: grid; place-items: center; flex: none; width: 46px; height: 46px; border-radius: var(--radius-control); font: 750 var(--type-subheading) var(--font-ui); }
  .repo-header h1 { margin: 0; color: var(--color-ink-1); font: 700 var(--type-title) var(--font-ui); overflow-wrap: anywhere; }
  .visibility { padding: 1px var(--space-2); border: var(--border-width) solid var(--repo-border); border-radius: var(--radius-pill); color: var(--color-ink-3); font: 600 var(--type-caption) var(--font-ui); text-transform: capitalize; }
  .repo-layout { display: grid; grid-template-columns: minmax(0, 1fr) clamp(200px, 16vw, 300px); gap: var(--space-5); }
  .repo-main { min-width: 0; }
  .star-area { display: grid; gap: var(--space-1); }
  .star-button, .revision-control, .current-reference { display: inline-flex; gap: var(--space-2); align-items: center; min-height: 31px; padding: var(--space-1) var(--space-2); border: var(--border-width) solid var(--repo-border); border-radius: var(--radius-control); background: var(--color-surface-2); color: var(--color-ink-1); font: 600 var(--type-meta) var(--font-ui); }
  .star-button, .revision-control { cursor: pointer; }
  .star-button[aria-pressed='true'] :global(svg) { fill: currentColor; }
  .star-button[aria-pressed='true'], .star-button:hover, .revision-control:hover { color: var(--color-signal-1); }
  .star-count { padding-inline-start: var(--space-2); border-inline-start: var(--border-width) solid var(--repo-border); color: var(--color-ink-3); }
  .star-error { color: var(--color-status-error); font: var(--type-caption) var(--font-ui); }
  .branch-picker { position: relative; max-width: 100%; }
  .revision-control { list-style: none; overflow-wrap: anywhere; }
  .revision-control::-webkit-details-marker { display: none; }
  .branch-menu { position: absolute; z-index: 10; inset-block-start: calc(100% + var(--space-1)); inset-inline-start: 0; width: min(260px, 75vw); max-height: 16rem; overflow: auto; padding: var(--space-1); border: var(--border-width) solid var(--repo-border); border-radius: var(--radius-control); }
  .branch-menu a { display: flex; justify-content: space-between; gap: var(--space-2); padding: var(--space-2); border-radius: var(--radius-control); font: var(--type-meta) var(--font-ui); text-decoration: none; overflow-wrap: anywhere; }
  .branch-menu a:hover, .branch-menu a[aria-current] { background: var(--color-surface-selected); }
  .branch-menu .all-branches { border-top: var(--border-width) solid var(--repo-border); color: var(--color-signal-1); }
  .branch-menu small { color: var(--color-ink-3); }
  .readme, .repo-availability { margin-top: var(--space-4); border: var(--border-width) solid var(--repo-border); border-radius: var(--radius-panel); background: var(--color-surface-2); }
  .repo-availability { padding: var(--space-4); }
  .readme header { display: flex; gap: var(--space-2); align-items: center; justify-content: space-between; padding: var(--space-3) var(--space-4); border-bottom: var(--border-width) solid var(--repo-border); background: var(--color-surface-3); border-radius: var(--radius-panel) var(--radius-panel) 0 0; }
  .readme h2 { scroll-margin-top: var(--space-4); display: flex; gap: var(--space-2); align-items: center; margin: 0; font: 650 var(--type-meta) var(--font-ui); }
  .readme header a { flex: none; color: var(--color-signal-1); font: var(--type-caption) var(--font-ui); }
  .readme__content { padding: var(--space-5); overflow-wrap: anywhere; }
  .repo-notice { margin: 0 0 var(--space-3); padding: var(--space-3); border: var(--border-width) solid var(--color-status-attention); border-radius: var(--radius-control); color: var(--color-ink-2); font: var(--type-meta) var(--font-ui); }
  .repo-error, .repo-loading { margin: var(--space-8) auto; padding: var(--space-6); text-align: center; color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .repo-error h1 { color: var(--color-ink-1); }
  .session-warning { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); padding: var(--space-3); color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }

  @media (max-width: 1050px) {
    .repo-layout { gap: var(--space-3); grid-template-columns: minmax(0, 1fr) 165px; }
  }
  @media (max-width: 960px) {
    .repo-layout { display: block; }
    .repo-header h1 { font-size: 1.45rem; }
    .project-avatar { width: 36px; height: 36px; }
    .readme__content { padding: var(--space-3); }
  }
</style>
