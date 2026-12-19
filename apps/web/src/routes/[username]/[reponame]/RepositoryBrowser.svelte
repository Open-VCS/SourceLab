<script lang="ts">
import { dismissOnBackdrop } from '$lib/components/dismiss-on-backdrop';
import { onMount, type Snippet, tick, untrack } from 'svelte';
import type { AssetMetadata, FileResponse, TreeEntry, TreeResponse } from '$lib/api/lore';
import { fetchLastChanges, type LastChange } from '$lib/api/last-changes';
import { isRequestAccessDenied, RequestStatusError } from '$lib/api/request';
import { formatDateTime, formatRelativeTime } from '$lib/format-date';
import { previewPlugins } from '$lib/preview-plugins.svelte';
import GLBPreview from '$lib/components/GLBPreview.svelte';
import MediaAssetPreview from '$lib/components/MediaAssetPreview.svelte';
import UnrealMetadataPreview from '$lib/components/UnrealMetadataPreview.svelte';
import { fetchFile, fetchFileOrAssetMetadata, fetchTree, findRepositoryFiles, imagePreviewUrl, rawFileUrl } from '$lib/api/lore';
import CodeLines from '$lib/components/CodeLines.svelte';
import { syntaxLanguageForPath } from '$lib/repositories/syntax-language';
import Icon from '$lib/components/Icon.svelte';
import NativeFileLock from '$lib/components/NativeFileLock.svelte';
import { authState } from '$lib/auth.svelte';
import MarkdownView from '$lib/components/MarkdownView.svelte';
import { maxVisibleSourceLines, parseSourceLine, restoreSourceRange, type SourceLineRange } from '$lib/repositories/source-lines';

type LatestCommit = {
  readonly revision: string;
  readonly summary: string;
  readonly author?: string;
  readonly committed_at?: string;
};

type Props = {
  readonly repoId: string;
  readonly repoSlug?: string;
  readonly repositoryHref?: string;
  readonly commitCount?: number;
  readonly revision?: string;
  readonly liveRevision?: string;
  readonly codeBranch?: string;
  readonly directoryRefresh?: number;
  readonly loadRootTree?: (repoId: string, ref: string | undefined, readScope?: string) => Promise<TreeResponse>;
  readonly branch?: string | null;
  readonly locationHref?: string;
  readonly reference?: Snippet;
  readonly actions?: Snippet;
  readonly commitsHref: string;
  readonly latestCommit: LatestCommit | null;
  readonly onVerifiedRevision?: (hash: string | null) => void;
  readonly onFileSelection?: (selected: boolean) => void;
  readonly onDirectorySelection?: (path: string | null, revision?: string) => void;
};

let { repoId, repoSlug = 'Repository', repositoryHref, commitCount, commitsHref, latestCommit, onFileSelection, onDirectorySelection, onVerifiedRevision, revision, liveRevision, codeBranch, directoryRefresh, loadRootTree, branch, locationHref, reference, actions }: Props = $props();
let currentPath = $state('');
let lastChangeSource = $state<{ path: string; revision: string; codeBranch?: string } | null>(null);
let lastChanges = $state.raw<ReadonlyMap<string, LastChange>>(new Map());
let lastChangeStatus = $state<'idle' | 'loading' | 'partial' | 'ready' | 'error'>('idle');

$effect(() => {
  if (!lastChangeSource) return;
  const { path, revision: pin, codeBranch: sharedBranch } = lastChangeSource;
  const controller = new AbortController();
  lastChangeStatus = 'loading';
  let timer: ReturnType<typeof setTimeout> | undefined;
  async function load() {
    const merged = new Map<string, LastChange>();
    let cursor: string | undefined;
    let retries = 0;
    let batches = 0;
    do {
      if (controller.signal.aborted) return;
      const resultSignal = AbortSignal.any([controller.signal, AbortSignal.timeout(7_000)]);
      try {
        const result = await fetchLastChanges({
          repoId, revision: pin, path, signal: resultSignal, cursor, offset: merged.size, codeBranch: sharedBranch,
        });
        if (controller.signal.aborted) return;
        for (const change of result.changes) merged.set(change.path, change);
        lastChanges = new Map(merged);
        cursor = result.cursor;
        retries = 0;
        if (!cursor || ++batches >= 128) {
          lastChangeStatus = result.complete ? 'ready' : 'partial';
          return;
        }
      } catch {
        if (controller.signal.aborted) return;
        if (++retries >= 3) {
          lastChangeStatus = merged.size ? 'partial' : 'error';
          return;
        }
      }
      await new Promise<void>((resolve) => {
        timer = setTimeout(resolve, retries ? 350 * retries : 100);
      });
    } while (!controller.signal.aborted);
  }
  void load();
  return () => {
    clearTimeout(timer);
    controller.abort();
  };
});

function historyRevisionHref(commitRevision: string): string {
  const [path, query] = commitsHref.split('?', 2);
  const params = new URLSearchParams(query);
  params.set('revision', commitRevision);
  return `${path}?${params}`;
}

function clearLastChanges(): void {
  lastChangeSource = null;
  lastChanges = new Map();
  lastChangeStatus = 'idle';
}

let entries = $state<readonly TreeEntry[]>([]);
let selectedFile = $state<FileResponse | null>(null);
let assetMetadata = $state<AssetMetadata | null>(null);
let fileCodeBranch = $state<string>();
let sourceRequested = $state(false);
let currentFile = $derived(selectedFile ?? assetMetadata);
let rasterFailed = $state(false);

$effect(() => {
  if (!previewPlugins.visible('raster')) {
    rasterFailed = false;
  }
});
let sharedReadFailure = $state(false);
// Unreal inspection starts automatically when mounted. On the shared public
// view it remains exact-pinned but only starts when someone opens it.
let loadSharedUnreal = $state(false);
let largeDownload = $state<string>();
let status = $state<'loading' | 'ready' | 'error'>('loading');
let error = $state<string | null>(null);
let failedRead = $state<(() => Promise<void>) | null>(null);
let fileBrowser = $state<HTMLElement>();
let breadcrumbs = $state<HTMLElement>();
let requestNumber = 0;
let selectedLines = $state<SourceLineRange | null>(null);
let codeLines = $state<ReturnType<typeof CodeLines>>();
let jumpValue = $state('');
let jumpError = $state(false);
let wrapLines = $state(true);
let language = $derived(syntaxLanguageForPath(selectedFile?.path ?? ''));
let lines = $derived((selectedFile?.content ?? '').split('\n'));
let visibleLineCount = $derived(Math.min(lines.length, maxVisibleSourceLines));
let finder = $state<HTMLDialogElement>();
let finderInput = $state<HTMLInputElement>();
let finderQuery = $state('');
let finderActive = $state(false);
let finderLoading = $state(false);
let finderError = $state(false);
let finderTruncated = $state(false);
let finderResults = $state<readonly TreeEntry[]>([]);
let copyStatus = $state('');
const dateFormatter = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeZone: 'UTC' });
const latestDate = $derived(latestCommit?.committed_at && !Number.isNaN(Date.parse(latestCommit.committed_at)) ? dateFormatter.format(new Date(latestCommit.committed_at)) : null);
const orderedEntries = $derived([...entries].sort((left, right) => left.kind.localeCompare(right.kind) || left.path.localeCompare(right.path)));
let imageMime = $derived(selectedFile?.mime?.startsWith('image/') ? selectedFile.mime : null);

const locationQuery = (path: string, file?: string, retainCurrentRevision = true): string => {
  const params = new URLSearchParams();
  const ref = revision ?? (retainCurrentRevision && typeof window !== 'undefined' ? new URLSearchParams(window.location.search).get('revision') : null);
  if (branch) params.set('branch', branch);
  if (ref) params.set('revision', ref);
  if (path) params.set('path', path);
  if (file) params.set('file', file);
  const query = params.toString();
  return query ? `?${query}` : '?';
};

const setLocation = (path: string, file?: string, pin?: string): void => {
  let query = locationQuery(path, file);
  if (pin) {
    const params = new URLSearchParams(query);
    params.set('revision', pin);
    query = `?${params}`;
  }
  window.history.pushState({}, '', query === '?' ? window.location.pathname : query);
};

function isRetryableRead(cause: unknown): boolean {
  return !(cause instanceof RequestStatusError) || cause.status === 408 || cause.status === 429 || cause.status >= 500;
}

const loadTree = async (path: string, background = false): Promise<void> => {
  const request = ++requestNumber;
  if (!background) {
    clearLastChanges();
    currentPath = path;
    selectedFile = null;
    assetMetadata = null;
    fileCodeBranch = undefined;
    loadSharedUnreal = false;
    onFileSelection?.(false);
    onDirectorySelection?.(path);
    error = null;
    sharedReadFailure = false;
    largeDownload = undefined;
    failedRead = null;
    status = 'loading';
  }
  try {
    const exact = revision ?? new URLSearchParams(window.location.search).get('revision');
    const ref = exact ?? liveRevision;
    const readScope = exact == null ? codeBranch : undefined;
    const folder = path || undefined;
    const response = !path && loadRootTree
      ? await loadRootTree(repoId, ref, readScope)
      : readScope
        ? await fetchTree(repoId, folder, ref, { codeBranch: readScope })
        : ref ? await fetchTree(repoId, folder, ref) : await fetchTree(repoId, folder);
    if (request !== requestNumber) return;
    if (readScope && ref && response.verified_revision !== ref.toLowerCase()) {
      throw new Error('The public tree did not match this branch revision. Return to live Code and try again.');
    }
    clearLastChanges();
    entries = response.entries;
    error = null;
    failedRead = null;
    onVerifiedRevision?.(response.verified_revision ?? null);
    onDirectorySelection?.(path, response.verified_revision ?? (ref && /^[a-f0-9]{64}$/i.test(ref) ? ref.toLowerCase() : undefined));
    if (response.verified_revision && response.entries.length > 0) {
      lastChangeSource = { path, revision: response.verified_revision, codeBranch: readScope };
    }
    status = 'ready';
  } catch (cause: unknown) {
    if (request !== requestNumber) return;
    if (background && status === 'ready') return;
    sharedReadFailure = !!codeBranch;
    error = codeBranch && cause instanceof Error ? cause.message : 'Failed to load repository content';
    failedRead = isRetryableRead(cause) ? () => loadTree(path) : null;
    status = 'error';
  }
};

const loadFile = async (
  path: string, treePin?: string, contentsOnly = false, sharedBranch?: string,
): Promise<void> => {
  const request = ++requestNumber;
  onDirectorySelection?.(null);
  sourceRequested = contentsOnly;
  fileCodeBranch = undefined;
  loadSharedUnreal = false;
  clearLastChanges();
  selectedFile = null;
  assetMetadata = null;
  rasterFailed = false;
  error = null;
  sharedReadFailure = false;
  largeDownload = undefined;
  failedRead = null;
  selectedLines = null;
  fileView = 'default';
  jumpValue = '';
  jumpError = false;
  status = 'loading';
  const params = new URLSearchParams(window.location.search);
  const ref = contentsOnly ? treePin : revision ?? params.get('revision') ?? treePin ?? liveRevision;
  const hash = window.location.hash;
  const hasLineIntent = params.has('line') || params.has('end') || /^#L/i.test(hash);
  const fullPin = ref && /^[a-f0-9]{64}$/i.test(ref) ? ref.toLowerCase() : undefined;
  try {
    const response = !contentsOnly && !hasLineIntent && fullPin
      ? sharedBranch ? await fetchFileOrAssetMetadata(repoId, path, fullPin, sharedBranch)
        : await fetchFileOrAssetMetadata(repoId, path, fullPin)
      : sharedBranch ? await fetchFile(repoId, path, ref, undefined, sharedBranch)
        : await fetchFile(repoId, path, ref);
    if (request !== requestNumber) return;
    if (sharedBranch && (response.path !== path || (fullPin && response.revision !== fullPin))) {
      throw new Error('The public file did not match this branch revision. Return to live Code and try again.');
    }
    fileCodeBranch = sharedBranch;
    if ('view' in response) assetMetadata = response;
    else selectedFile = response;
    const restored = 'view' in response || response.is_binary
      ? null
      : restoreSourceRange(params, hash, visibleLineCount);
    selectedLines = restored;
    fileView = restored ? 'source' : 'default';
    if (response.revision && ref !== response.revision) {
      params.set('revision', response.revision);
      window.history.replaceState({}, '', `${window.location.pathname}?${params.toString()}${window.location.hash}`);
    }
    onFileSelection?.(true);
    onVerifiedRevision?.(/^[0-9a-f]{64}$/i.test(response.revision) ? response.revision.toLowerCase() : null);
    status = 'ready';
    if (restored) {
      await tick();
      if (request === requestNumber) codeLines?.scrollToLine(restored.start, false);
    }
  } catch (cause: unknown) {
    if (request !== requestNumber) return;
    sharedReadFailure = !!sharedBranch;
    if (sharedBranch && fullPin && cause instanceof RequestStatusError && cause.status === 413) {
      largeDownload = rawFileUrl(repoId, path, fullPin, true, sharedBranch);
    }
    const unavailable = isRequestAccessDenied(cause) || (cause instanceof RequestStatusError && cause.status === 404);
    error = unavailable ? 'This file is unavailable.' : cause instanceof Error ? cause.message : 'Failed to load file';
    failedRead = isRetryableRead(cause) ? () => loadFile(path, treePin, contentsOnly, sharedBranch) : null;
    status = 'error';
  }
};

function retryRead(event: MouseEvent): void {
  if (!failedRead) return;
  // Retry replaces the error actions while loading. Keep keyboard focus in Code.
  if (document.activeElement === event.currentTarget) fileBrowser?.focus({ preventScroll: true });
  void failedRead();
}

const setLineSelection = ({ start, end }: SourceLineRange): void => {
  selectedLines = { start, end };
  const params = new URLSearchParams(window.location.search);
  params.set('line', String(start));
  if (end !== start) params.set('end', String(end));
  else params.delete('end');
  const fragment = start === end ? `L${start}` : `L${start}-L${end}`;
  window.history.replaceState({}, '', `${window.location.pathname}?${params.toString()}#${fragment}`);
};

const selectLine = (line: number, event: MouseEvent): void => {
  setLineSelection(event.shiftKey && selectedLines
    ? { start: Math.min(selectedLines.start, line), end: Math.max(selectedLines.end, line) }
    : { start: line, end: line });
};

const jumpToLine = (event: SubmitEvent): void => {
  event.preventDefault();
  const line = parseSourceLine(jumpValue, visibleLineCount);
  jumpError = line === null;
  if (line === null) return;
  setLineSelection({ start: line, end: line });
  codeLines?.scrollToLine(line, true);
};

const copyText = async (text: string): Promise<void> => { await navigator.clipboard.writeText(text); };

function beginNavigation(event: MouseEvent): boolean {
  if (event.metaKey || event.ctrlKey || event.altKey || event.shiftKey) return false;
  event.preventDefault();
  // Rows and the file's Back link disappear during loading. Keep focus in
  // Code and reveal the path before replacing them, not after a slow read.
  if (event.currentTarget instanceof HTMLElement && fileBrowser?.contains(event.currentTarget)) {
    if (document.activeElement === event.currentTarget) fileBrowser.focus({ preventScroll: true });
    breadcrumbs?.scrollIntoView?.({ block: 'nearest' });
  }
  return true;
}

const openDirectory = (path: string, event: MouseEvent): void => {
  if (!beginNavigation(event)) return;
  setLocation(path);
  void loadTree(path);
};

const openFile = (path: string, event: MouseEvent): void => {
  if (!beginNavigation(event)) return;
  const dir = path.split('/').slice(0, -1).join('/') || currentPath;
  const explicitPin = revision ?? new URLSearchParams(window.location.search).get('revision');
  const treePin = !explicitPin && status === 'ready' && !currentFile && lastChangeSource?.path === dir &&
    entries.some((entry) => entry.kind === 'file' && entry.path === path) ? lastChangeSource.revision : undefined;
  currentPath = dir;
  const sharedBranch = !explicitPin ? codeBranch : undefined;
  setLocation(dir, path, treePin);
  // The clicked tree row still belongs to this shared view. A bookmark of
  // its newly written URL, by contrast, explicitly requests an old revision.
  void loadFile(path, treePin, false, sharedBranch);
};

const restoreLocation = (): void => {
  const params = new URLSearchParams(window.location.search);
  const file = params.get('file');
  const path = params.get('path') ?? '';
  if (file) {
    currentPath = path;
    void loadFile(file, undefined, false, params.has('revision') ? undefined : codeBranch);
  } else {
    void loadTree(path);
  }
};

const breadcrumbPath = (index: number): string =>
  currentPath
    .split('/')
    .slice(0, index + 1)
    .join('/');

const fileName = (path: string): string => path.split('/').at(-1) ?? path;
let fileView = $state<'default' | 'preview' | 'source'>('default');
const builtInMarkdown = $derived(/\.md$/i.test(selectedFile?.path ?? ''));
const customMarkdown = $derived(!selectedFile?.truncated && previewPlugins.rendersMarkdown(selectedFile?.path ?? ''));
const isMarkdown = $derived(builtInMarkdown || customMarkdown);
const showSource = $derived(fileView === 'source' || (fileView === 'default' && !builtInMarkdown));

let previousLocation: string | undefined;
$effect(() => {
  const href = locationHref;
  const tip = liveRevision;
  // A failed background read can be retried on the next successful tip check.
  void directoryRefresh;
  if (!href) return;
  untrack(() => {
    if (href !== previousLocation) {
      // External in-app navigation changes SvelteKit's URL directly; the
      // browser history listener also handles directory back/forward.
      previousLocation = href;
      restoreLocation();
    } else if (tip) {
      const params = new URLSearchParams(window.location.search);
      if (!params.has('revision') && !params.has('file')) void loadTree(params.get('path') ?? '', true);
    }
  });
});

function showFinder(): void {
  finderQuery = '';
  finderResults = [];
  finderError = false;
  finderTruncated = false;
  finderActive = true;
  finder?.showModal();
  finderInput?.focus();
}

$effect(() => {
  const needle = finderQuery.trim();
  if (!finderActive || !needle) {
    finderResults = [];
    finderLoading = false;
    finderError = false;
    finderTruncated = false;
    return;
  }
  let current = true;
  finderLoading = true;
  finderError = false;
  const timer = window.setTimeout(() => {
    const ref = revision ?? liveRevision;
    const request = codeBranch ? findRepositoryFiles(repoId, needle, ref, codeBranch)
      : findRepositoryFiles(repoId, needle, ref);
    void request.then((result) => {
      if (!current) return;
      finderResults = result.items;
      finderTruncated = result.truncated;
    }).catch(() => {
      if (current) finderError = true;
    }).finally(() => {
      if (current) finderLoading = false;
    });
  }, 200);
  return () => { current = false; window.clearTimeout(timer); };
});

function chooseResult(path: string, event: MouseEvent): void {
  if (event.metaKey || event.ctrlKey || event.altKey || event.shiftKey) return;
  currentPath = path.split('/').slice(0, -1).join('/');
  openFile(path, event);
  finder?.close();
}

async function copyRevision(): Promise<void> {
  if (!latestCommit) return;
  try {
    await copyText(latestCommit.revision);
    copyStatus = 'Revision copied';
  } catch {
    copyStatus = 'Could not copy revision';
  }
}

onMount(() => {
  if (!locationHref) restoreLocation();
  window.addEventListener('popstate', restoreLocation);
  return () => {
    requestNumber++;
    window.removeEventListener('popstate', restoreLocation);
  };
});
</script>

<div class="browse-toolbar">
  <div class="browse-reference">
    {#if reference}{@render reference()}{/if}
    <nav class="repo-breadcrumbs" aria-label="Repository path" bind:this={breadcrumbs}>
      <a href={locationQuery('')} onclick={(event) => openDirectory('', event)}>{repoSlug}</a>
      {#each currentPath.split('/').filter(Boolean) as segment, index}
        <span aria-hidden="true">/</span>
        <a href={locationQuery(breadcrumbPath(index))} onclick={(event) => openDirectory(breadcrumbPath(index), event)}>{segment}</a>
      {/each}
    </nav>
  </div>
  <div class="browse-actions">
    <button class="browse-button" type="button" onclick={showFinder}><Icon name="search" /> Find file</button>
    {#if repositoryHref}<a class="browse-button" href={`${repositoryHref}/code-search`}>Code search</a>{/if}
    {#if actions}{@render actions()}{/if}
  </div>
</div>

{#if latestCommit}
  <div class="latest-commit">
    <div class="commit-identity" aria-hidden="true"><Icon name="commit" /></div>
    <div class="latest-main">
      <div class="latest-commit__summary" title={latestCommit.summary}>{latestCommit.summary}</div>
      {#if latestCommit.author || latestDate}
        <div class="latest-attribution">{latestCommit.author ?? ''}{latestCommit.author && latestDate ? ' · ' : ''}{#if latestDate}<time datetime={latestCommit.committed_at}>{latestDate}</time>{/if}</div>
      {/if}
    </div>
    <div class="commit-actions">
      <a class="latest-commit__hash" href={historyRevisionHref(latestCommit.revision)}>{latestCommit.revision.slice(0, 8)}</a>
      <button data-success={copyStatus === 'Revision copied'} class="browse-button copy-revision" type="button" aria-label="Copy revision" title="Copy revision" onclick={copyRevision}><Icon name={copyStatus === 'Revision copied' ? 'check' : 'copy'} /></button>
      <a class="browse-button history-link" href={commitsHref}>History</a>
      <span class="sr-only" role="status">{copyStatus}</span>
    </div>
  </div>
{/if}

<dialog use:dismissOnBackdrop class="file-finder overlay-glass" bind:this={finder} onclose={() => { finderActive = false; }} aria-labelledby="file-finder-title">
  <div class="finder-heading">
    <h2 id="file-finder-title">Find file</h2>
    <button class="browse-button" type="button" aria-label="Close file search" onclick={() => finder?.close()}><Icon name="close" /></button>
  </div>
  <label for="file-finder-query">Search file names and paths</label>
  <input id="file-finder-query" bind:this={finderInput} type="search" placeholder="e.g. README.md" maxlength={128} bind:value={finderQuery} autocomplete="off" />
  {#if finderLoading}
    <p role="status">Searching files…</p>
  {:else if finderError}
    <p role="alert">Could not search repository files.</p>
  {:else if finderQuery.trim()}
    {#if finderResults.length === 0}
      <p role="status">No matching files.</p>
    {:else}
      <ul aria-label="Matching files">
        {#each finderResults as entry (entry.path)}
          <li><a href={locationQuery(entry.path.split('/').slice(0, -1).join('/'), entry.path)} onclick={(event) => chooseResult(entry.path, event)}><Icon name="file-text" />{entry.path}</a></li>
        {/each}
      </ul>
      {#if finderTruncated}<p>Refine your search to see more specific results.</p>{/if}
    {/if}
  {/if}
</dialog>

<section class="file-browser" aria-labelledby="files-heading" tabindex="-1" bind:this={fileBrowser}>
  <h2 id="files-heading" class="sr-only">{currentPath || 'Repository files'}</h2>
  {#if commitCount !== undefined}<a class="commit-count" href={commitsHref}>{commitCount} commit{commitCount !== 1 ? 's' : ''}</a>{/if}
  {#if status === 'loading'}
    <div class="file-status" role="status">Loading repository content…</div>
  {:else if error}
    <div class="file-status file-status--error" role="alert">
      <p>{error}</p>
      <div class="browse-actions">
        {#if largeDownload}<a class="browse-button" href={largeDownload}>Download original</a>{/if}
        {#if failedRead}<button class="browse-button" type="button" onclick={retryRead}>Retry</button>{/if}
        {#if sharedReadFailure && repositoryHref}
          <a href={branch ? repositoryHref + '?' + new URLSearchParams({ branch }).toString() : repositoryHref}>Back to live Code</a>
        {:else}
          <a href={locationQuery('')} onclick={(event) => openDirectory('', event)}>Back to repository root</a>
        {/if}
      </div>
    </div>
  {:else if currentFile}
    <div class="file-content">
      <div class="file-content__header">
        <h3>{fileName(currentFile.path)}</h3>
        <a href={locationQuery(currentPath)} onclick={(event) => openDirectory(currentPath, event)}>
          Back to directory
        </a>
      </div>
      {#if authState.isAuthenticated && /^[a-f0-9]{64}$/i.test(currentFile.revision)}
        {#key JSON.stringify([repoId, branch, currentFile.revision, currentFile.path])}
          <NativeFileLock {repoId} branch={branch ?? undefined} revision={currentFile.revision} path={currentFile.path} />
        {/key}
      {/if}
      {#snippet unrealTrigger()}
        <div class="file-status">
          <button class="browse-button" type="button" onclick={() => loadSharedUnreal = true}>Open Unreal preview</button>
        </div>
      {/snippet}
      {#snippet rasterPreview(file: Pick<FileResponse, 'path' | 'revision'>)}
        {#if rasterFailed}
          <p class="file-status" role="status">This image could not be previewed. You can download the original.</p>
        {:else}
          <div class="image-preview"><img src={imagePreviewUrl(repoId, file.path, file.revision, fileCodeBranch)} alt={`Preview of ${fileName(file.path)}`} onerror={() => rasterFailed = true} /></div>
        {/if}
      {/snippet}
      {#if assetMetadata}
        <div class="file-content__toolbar asset-toolbar">
          <span class="file-meta">{assetMetadata.path} · {assetMetadata.size} bytes · {assetMetadata.revision.slice(0, 12)}</span>
          <fieldset class="asset-actions" aria-label="File actions">
            <a class="browse-button" href={rawFileUrl(repoId, assetMetadata.path, assetMetadata.revision, false, fileCodeBranch)}>Raw</a>
            <a class="browse-button" href={rawFileUrl(repoId, assetMetadata.path, assetMetadata.revision, true, fileCodeBranch)}>Download original</a>
            <button class="browse-button" type="button" onclick={() => assetMetadata && loadFile(assetMetadata.path, assetMetadata.revision, true, fileCodeBranch)}>View file contents</button>
          </fieldset>
        </div>
        {#if assetMetadata.preview_plugin === 'raster' && previewPlugins.visible('raster')}
          {@render rasterPreview(assetMetadata)}
        {:else if assetMetadata.preview_plugin === 'glb' && previewPlugins.visible('glb')}
          <GLBPreview {repoId} file={assetMetadata} showDownload={false} />
        {:else if assetMetadata.preview_plugin === 'media' && previewPlugins.visible('media')}
          <MediaAssetPreview {repoId} file={assetMetadata} showDownload={false} deferPreview={!!fileCodeBranch} />
        {:else if assetMetadata.preview_plugin === 'unreal' && previewPlugins.visible('unreal')}
          {#if fileCodeBranch && !loadSharedUnreal}{@render unrealTrigger()}
          {:else}
            {#key JSON.stringify([repoId, assetMetadata.revision, assetMetadata.path])}
              <UnrealMetadataPreview {repoId} file={assetMetadata} />
            {/key}
          {/if}
        {/if}
      {:else if !sourceRequested && selectedFile?.is_binary && previewPlugins.visible('raster') && imageMime}
        {@render rasterPreview(selectedFile)}
        <a href={rawFileUrl(repoId, selectedFile.path, selectedFile.revision, true, fileCodeBranch)}>Download original</a>
      {:else if !sourceRequested && selectedFile && previewPlugins.visible('glb') && /\.(glb|gltf|obj)$/i.test(selectedFile.path) && /^[a-f0-9]{64}$/i.test(selectedFile.revision)}
        {#key JSON.stringify([repoId, selectedFile.revision, selectedFile.path])}
          <GLBPreview {repoId} file={selectedFile} showDownload={!fileCodeBranch} />
        {/key}
        {#if fileCodeBranch}<a href={rawFileUrl(repoId, selectedFile.path, selectedFile.revision, true, fileCodeBranch)}>Download original</a>{/if}
      {:else if !sourceRequested && selectedFile?.is_binary && previewPlugins.visible('media') && /\.(wav|webm)$/i.test(selectedFile.path) && /^[a-f0-9]{64}$/i.test(selectedFile.revision)}
        {#key JSON.stringify([repoId, selectedFile.revision, selectedFile.path])}
          <MediaAssetPreview {repoId} file={selectedFile} showDownload={!fileCodeBranch} deferPreview={!!fileCodeBranch} />
        {/key}
        {#if fileCodeBranch}<a href={rawFileUrl(repoId, selectedFile.path, selectedFile.revision, true, fileCodeBranch)}>Download original</a>{/if}
      {:else if !sourceRequested && selectedFile?.is_binary && previewPlugins.visible('unreal') && /\.(uasset|umap)$/i.test(selectedFile.path) && /^[a-f0-9]{64}$/i.test(selectedFile.revision)}
        {#key JSON.stringify([repoId, selectedFile.revision, selectedFile.path])}
          {#if fileCodeBranch && !loadSharedUnreal}{@render unrealTrigger()}
          {:else}<UnrealMetadataPreview {repoId} file={selectedFile} />{/if}
        {/key}
        <a href={rawFileUrl(repoId, selectedFile.path, selectedFile.revision, true, fileCodeBranch)}>Download original</a>
      {:else if selectedFile?.is_binary}
        <p class="file-status">
          Binary file cannot be displayed in the browser.
          <a href={rawFileUrl(repoId, selectedFile.path, selectedFile.revision, true, fileCodeBranch)}>Download original</a>
        </p>
      {:else if selectedFile}
        <div class="file-content__toolbar">
          <span class="file-meta">{selectedFile.path} · {selectedFile.size ?? new TextEncoder().encode(selectedFile.content).length} bytes · {selectedFile.revision.slice(0, 12)}</span>
          <label><input type="checkbox" bind:checked={wrapLines} /> Wrap lines</label>
          <button type="button" onclick={() => copyText(selectedFile?.content ?? '')}>Copy file</button>
          <a href={rawFileUrl(repoId, selectedFile.path, selectedFile.revision, false, fileCodeBranch)}>Raw</a>
          <a href={rawFileUrl(repoId, selectedFile.path, selectedFile.revision, true, fileCodeBranch)}>Download</a>
          {#if isMarkdown}
            <!-- biome-ignore lint/a11y/useSemanticElements: role="group" with an accessible name is valid ARIA for the view toggles; <fieldset> implies form-control grouping. -->
            <div class="file-content__views" role="group" aria-label="File view">
              <button type="button" aria-pressed={!showSource} onclick={() => fileView = 'preview'}>Preview</button>
              <button type="button" aria-pressed={showSource} onclick={() => fileView = 'source'}>Source</button>
            </div>
          {/if}
        </div>
        {#if selectedFile.truncated}
          <p class="file-status">This file is too large to show completely. Download the full file to view the rest.</p>
        {/if}
        {#if isMarkdown && !showSource}
          <MarkdownView source={selectedFile.content} repository={repositoryHref ? {
            repositoryHref, repositoryId: repoId, path: selectedFile.path, revision: selectedFile.revision || revision, branch, codeBranch: fileCodeBranch,
          } : undefined} />
        {:else}
          <form class="line-jump" onsubmit={jumpToLine}>
            <label for="source-line-jump">Go to line</label>
            <input id="source-line-jump" type="text" inputmode="numeric" autocomplete="off"
              bind:value={jumpValue} oninput={() => jumpError = false}
              aria-invalid={jumpError} aria-describedby={jumpError ? 'source-line-error' : undefined} />
            <button type="submit">Go</button>
            {#if jumpError}<span id="source-line-error" role="alert">Enter a line from 1 to {visibleLineCount}.</span>{/if}
          </form>
          <CodeLines bind:this={codeLines} {lines} {language} wrap={wrapLines} selected={selectedLines} onSelect={selectLine} />
          {#if selectedLines}<button type="button" onclick={() => copyText(lines.slice((selectedLines?.start ?? 1) - 1, selectedLines?.end ?? 1).join('\n'))}>Copy selected lines</button>{/if}
        {/if}
      {/if}
    </div>
  {:else if entries.length === 0}
    <div class="file-empty"><p>This managed Lore directory contains no files.</p></div>
  {:else}
    <table class="file-list" aria-label="Files and directories">
      <thead><tr><th scope="col">Name</th><th scope="col">Last commit</th><th scope="col">Updated</th></tr></thead>
      <tbody>
        {#if currentPath}
          <tr>
            <td><button class="file-row" type="button" aria-label="Parent directory" onclick={(event) => openDirectory(currentPath.split('/').slice(0, -1).join('/'), event)}><Icon name="arrow-left" /> ..</button></td>
            <td></td><td></td>
          </tr>
        {/if}
        {#each orderedEntries as entry (entry.path)}
          {@const change = lastChanges.get(entry.path)}
          <tr>
            <td>
              <button class="file-row" type="button" onclick={(event) => entry.kind === 'dir' ? openDirectory(entry.path, event) : openFile(entry.path, event)}>
                <span class="file-icon" class:directory={entry.kind === 'dir'}><Icon name={entry.kind === 'dir' ? 'folder' : 'file-text'} /></span>
                <span class="file-name">{fileName(entry.path)}</span>
              </button>
            </td>
            <td class="last-change-summary">
              {#if change}
                <a href={historyRevisionHref(change.revision)} title={`${change.summary} (${change.revision.slice(0, 8)})`}>{change.summary}</a>
              {/if}
            </td>
            <td class="last-change-date">
              {#if change?.committed_at}
                <time datetime={change.committed_at} title={formatDateTime(change.committed_at)}>{formatRelativeTime(change.committed_at)}</time>
              {/if}
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
    {#if lastChangeStatus === 'loading'}
      <p class="last-change-status" role="status">Loading last changes…</p>
    {:else if lastChangeStatus === 'partial'}
      <p class="last-change-status" role="status">Last changes are shown where recent history could verify them.</p>
    {:else if lastChangeStatus === 'error'}
      <p class="last-change-status" role="status">Last changes are unavailable.</p>
    {/if}
  {/if}
</section>

<style>
  .file-browser, .file-content { min-width: 0; border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); overflow: hidden; }
  .file-content { border: 0; }
  .file-content__header { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--space-3); padding: var(--space-3) var(--space-4); border-bottom: var(--border-width) solid var(--color-line-1); color: var(--color-ink-3); background: var(--color-surface-1); font: var(--type-caption) var(--font-ui); }
  .file-content__header h3 { margin: 0; color: var(--color-ink-1); font: 650 var(--type-body) var(--font-ui); overflow-wrap: anywhere; }
  .browse-toolbar, .browse-reference, .browse-actions { display: flex; align-items: center; flex-wrap: wrap; gap: var(--space-2); min-width: 0; }
  .browse-toolbar { justify-content: space-between; gap: var(--space-2); margin-bottom: var(--space-3); }
  .browse-actions { margin-inline-start: auto; }
  .browse-button { display: inline-flex; align-items: center; gap: var(--space-1); min-height: 31px; padding: var(--space-1) var(--space-2); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); font: 600 var(--type-meta) var(--font-ui); text-decoration: none; cursor: pointer; }
  .browse-button:hover { color: var(--color-signal-1); background: var(--color-surface-selected); }
  .repo-breadcrumbs { display: flex; align-items: center; flex-wrap: wrap; gap: var(--space-2); color: var(--color-ink-3); min-width: 0; overflow-wrap: anywhere; font: 600 var(--type-meta) var(--font-ui); }
  .repo-breadcrumbs a, .file-content__header a, .file-status a, .commit-count { color: var(--color-signal-1); }
  .commit-count { display: block; padding: var(--space-2) var(--space-3); font: var(--type-caption) var(--font-ui); }
  .latest-commit { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); min-width: 0; padding: var(--space-2) var(--space-3); margin-bottom: var(--space-3); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); color: var(--color-ink-2); background: var(--color-surface-2); font: var(--type-caption) var(--font-ui); }
  .commit-identity { flex: none; display: grid; place-items: center; width: 28px; height: 28px; border-radius: var(--radius-control); background: var(--color-surface-selected); color: var(--color-signal-1); }
  .latest-main { min-width: 0; flex: 1 1 10rem; }
  .latest-commit__summary { overflow: hidden; color: var(--color-ink-1); font: 650 var(--type-meta) var(--font-ui); text-overflow: ellipsis; white-space: nowrap; }
  .latest-attribution { margin-top: 2px; color: var(--color-ink-3); }
  .commit-actions { display: flex; gap: var(--space-1); align-items: center; margin-inline-start: auto; }
  .latest-commit__hash { flex: none; color: var(--color-signal-1); font: var(--type-caption) var(--font-mono); padding: var(--space-1); }
  .copy-revision { padding-inline: var(--space-2); }
  .file-list { width: 100%; border-collapse: collapse; table-layout: fixed; background: var(--color-surface-2); }
  .file-list thead { color: var(--color-ink-1); background: var(--color-surface-3); font: 650 var(--type-meta) var(--font-ui); text-align: left; }
  .file-list th, .file-list td { padding: 0; border-bottom: var(--border-width) solid var(--color-line-1); }
  .file-list th { padding: var(--space-2) var(--space-3); }
  .file-list td:last-child { padding-inline: var(--space-3); color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .file-list th:first-child { width: 36%; }
  .file-list th:last-child { width: 23%; }
  .file-list td.last-change-summary { padding-inline: var(--space-3); }
  .last-change-summary a { display: block; color: var(--color-ink-2); font: var(--type-meta) var(--font-ui); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .last-change-summary a:hover { color: var(--color-signal-1); }
  .last-change-date { overflow-wrap: anywhere; }
  .last-change-status { margin: 0; padding: var(--space-2) var(--space-3); border-top: var(--border-width) solid var(--color-line-1); color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
  .file-list th:last-child, .file-list td:last-child { text-align: right; }
  .file-list tbody tr:last-child td { border-bottom: 0; }
  .file-list tbody tr:hover { background: var(--color-surface-selected); }
  .file-row { display: flex; align-items: center; gap: var(--space-2); min-width: 0; width: 100%; min-height: 41px; padding: var(--space-1) var(--space-3); border: 0; color: var(--color-ink-1); background: transparent; font: var(--type-meta) var(--font-ui); text-align: left; cursor: pointer; }
  .file-row:focus-visible, .browse-button:focus-visible, .repo-breadcrumbs a:focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: -2px; }
  .file-icon.directory { color: var(--color-signal-1); }
  .file-icon { display: flex; font-size: 16px; flex: none; color: var(--color-ink-3); }
  .file-name { min-width: 0; overflow-wrap: anywhere; }
  .file-row:hover .file-name { color: var(--color-signal-1); text-decoration: underline; }
  @media (max-width: 600px) {
    .file-list, .file-list tbody { display: block; }
    .file-list thead { position: absolute; inline-size: 1px; block-size: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
    .file-list tbody tr { display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: center; }
    .file-list tbody tr + tr { border-top: var(--border-width) solid var(--color-line-1); }
    .file-list td { min-width: 0; border: 0; }
    .file-list td:first-child { grid-column: 1 / -1; }
    .file-list td.last-change-summary { padding-inline: calc(var(--space-3) + var(--space-6)) 0; }
    .last-change-summary a { padding-block: var(--space-1) var(--space-2); font: var(--type-caption) var(--font-ui); }
    .last-change-date time { display: block; padding-block: var(--space-1) var(--space-2); }
  }
  .file-finder { width: min(calc(100% - var(--space-6)), 32rem); max-height: min(75dvh, 38rem); padding: var(--space-4); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); color: var(--color-ink-1); font: var(--type-body) var(--font-ui); }
  .file-finder::backdrop { background: rgb(10 15 25 / 42%); }
  .finder-heading { display: flex; justify-content: space-between; align-items: center; gap: var(--space-2); margin-bottom: var(--space-3); }
  .finder-heading h2 { margin: 0; font: 650 var(--type-subheading) var(--font-ui); }
  .file-finder label { display: block; margin-bottom: var(--space-1); color: var(--color-ink-2); }
  .file-finder input { width: 100%; padding: var(--space-2) var(--space-3); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); font: var(--type-body) var(--font-ui); }
  .file-finder ul { padding: 0; list-style: none; }
  .file-finder a { display: flex; align-items: center; gap: var(--space-2); padding: var(--space-2); color: var(--color-signal-1); text-decoration: none; overflow-wrap: anywhere; }
  .file-finder a:hover { background: var(--color-surface-selected); }
  .file-finder a :global(svg) { flex: none; }
  .sr-only { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
  .file-status, .file-empty { padding: var(--space-8); color: var(--color-ink-2); }
  .file-status p, .file-empty p { margin: 0 0 var(--space-3); }
  .file-status--error { color: var(--color-status-error); }
  :global(.file-content pre) { margin: 0; padding: var(--space-6); overflow-x: auto; color: var(--color-ink-1); background: var(--color-surface-2); font: var(--type-code) var(--font-mono); white-space: pre-wrap; }
  :global(.file-content__toolbar) { display: flex; justify-content: flex-end; padding: var(--space-2) var(--space-4) 0; }
  :global(.file-content__toolbar) { align-items: center; flex-wrap: wrap; gap: var(--space-3); justify-content: flex-start; color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
  .file-meta { min-inline-size: 0; margin-right: auto; overflow-wrap: anywhere; }
  .asset-toolbar { row-gap: var(--space-2); }
  .asset-toolbar .file-meta { margin-right: 0; }
  .asset-actions { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); min-width: 0; margin: 0; padding: 0; border: 0; }
  .asset-actions .browse-button { text-decoration: none; max-width: 100%; white-space: normal; overflow-wrap: anywhere; }
  :global(.image-preview) { padding: var(--space-6); text-align: center; background: var(--color-surface-2); }
  :global(.image-preview img) { max-width: 100%; max-height: 70vh; object-fit: contain; }
  :global(.file-content__views) { display: flex; gap: var(--space-1); padding: 3px; border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); background: var(--color-surface-1); }
  :global(.file-content__views button) { padding: var(--space-1) var(--space-3); border: 0; border-radius: var(--radius-control); color: var(--color-ink-2); background: transparent; font: var(--type-caption) var(--font-ui); cursor: pointer; }
  :global(.file-content__views button[aria-pressed='true']) { color: var(--color-signal-1); background: var(--color-surface-selected); }
  .line-jump { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); padding: var(--space-2) var(--space-4); font: var(--type-caption) var(--font-ui); }
  .line-jump input, .line-jump button { padding: var(--space-1) var(--space-2); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-1); font: inherit; }
  .line-jump input { width: 7ch; }
  .line-jump button { cursor: pointer; }
  .line-jump [role='alert'] { color: var(--color-status-error); }
  @media (max-width: 640px) { .file-content__header { align-items: flex-start; } .commit-actions { margin-inline-start: 0; } }
</style>
