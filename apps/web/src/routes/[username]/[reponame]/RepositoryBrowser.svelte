<script lang="ts">
import { onMount, tick } from 'svelte';
import type { FileResponse, TreeEntry } from '$lib/api/lore';
import { fetchFile, fetchTree, rawFileUrl } from '$lib/api/lore';
import MarkdownView from '$lib/components/MarkdownView.svelte';
// biome-ignore lint/correctness/noUnusedImports: referenced by the Svelte template
import Icon from '$lib/components/Icon.svelte';
import CodeLines from '$lib/components/CodeLines.svelte';
import { maxVisibleSourceLines, parseSourceLine, restoreSourceRange, type SourceLineRange } from '$lib/repositories/source-lines';

type LatestCommit = {
  readonly revision: string;
  readonly summary: string;
};

type Props = {
  readonly repoId: string;
  readonly commitCount: number;
  readonly commitsHref: string;
  readonly latestCommit: LatestCommit | null;
  readonly onFileSelection?: (selected: boolean) => void;
};

// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
let { repoId, commitCount, commitsHref, latestCommit, onFileSelection }: Props = $props();
let currentPath = $state('');
// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
let entries = $state<readonly TreeEntry[]>([]);
// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
let selectedFile = $state<FileResponse | null>(null);
// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
let status = $state<'loading' | 'ready' | 'error'>('loading');
// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
let error = $state<string | null>(null);
let requestNumber = 0;
let selectedLines = $state<SourceLineRange | null>(null);
let codeLines = $state<ReturnType<typeof CodeLines>>();
let jumpValue = $state('');
let jumpError = $state(false);
let wrapLines = $state(true);
let language = $derived((selectedFile?.path.split('.').at(-1) ?? 'text').toLowerCase());
let lines = $derived((selectedFile?.content ?? '').split('\n'));
let visibleLineCount = $derived(Math.min(lines.length, maxVisibleSourceLines));
let imageMime = $derived(selectedFile?.mime?.startsWith('image/') ? selectedFile.mime : null);

const setLocation = (path: string, file?: string): void => {
  const params = new URLSearchParams();
  const revision = new URLSearchParams(window.location.search).get('revision');
  if (revision) params.set('revision', revision);
  if (path) params.set('path', path);
  if (file) params.set('file', file);
  const query = params.toString();
  window.history.pushState(
    {},
    '',
    query ? `?${query}` : window.location.pathname,
  );
};

const loadTree = async (path: string): Promise<void> => {
  const request = ++requestNumber;
  currentPath = path;
  selectedFile = null;
  onFileSelection?.(false);
  error = null;
  status = 'loading';
  try {
    const response = await fetchTree(repoId, path || undefined);
    if (request !== requestNumber) return;
    entries = response.entries;
    status = 'ready';
  } catch {
    if (request !== requestNumber) return;
    error = 'Failed to load repository content';
    status = 'error';
  }
};

const loadFile = async (path: string): Promise<void> => {
  const request = ++requestNumber;
  selectedFile = null;
  error = null;
  selectedLines = null;
  showSource = false;
  jumpValue = '';
  jumpError = false;
  status = 'loading';
  try {
    const params = new URLSearchParams(window.location.search);
    const revision = params.get('revision') ?? undefined;
    const response = await fetchFile(repoId, path, revision);
    if (request !== requestNumber) return;
    selectedFile = response;
    const restored = response.is_binary
      ? null
      : restoreSourceRange(params, window.location.hash, visibleLineCount);
    selectedLines = restored;
    showSource = restored !== null;
    if (response.revision && revision !== response.revision) {
      params.set('revision', response.revision);
      window.history.replaceState({}, '', `${window.location.pathname}?${params.toString()}${window.location.hash}`);
    }
    onFileSelection?.(true);
    status = 'ready';
    if (restored) {
      await tick();
      if (request === requestNumber) codeLines?.scrollToLine(restored.start, false);
    }
  } catch (cause: unknown) {
    if (request !== requestNumber) return;
    error = cause instanceof Error ? cause.message : 'Failed to load file';
    status = 'error';
  }
};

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

// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
const openDirectory = (path: string, event: MouseEvent): void => {
  event.preventDefault();
  setLocation(path);
  void loadTree(path);
};

// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
const openFile = (path: string, event: MouseEvent): void => {
  event.preventDefault();
  setLocation(currentPath, path);
  void loadFile(path);
};

const restoreLocation = (): void => {
  const params = new URLSearchParams(window.location.search);
  const file = params.get('file');
  const path = params.get('path') ?? '';
  if (file) {
    currentPath = path;
    void loadFile(file);
  } else {
    void loadTree(path);
  }
};

// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
const breadcrumbPath = (index: number): string =>
  currentPath
    .split('/')
    .slice(0, index + 1)
    .join('/');

// biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
const fileName = (path: string): string => path.split('/').at(-1) ?? path;
let showSource = $state(false);
const isMarkdown = $derived(/\.md$/i.test(selectedFile?.path ?? ''));

onMount(() => {
  restoreLocation();
  window.addEventListener('popstate', restoreLocation);
  return () => window.removeEventListener('popstate', restoreLocation);
});
</script>

<section class="file-browser" aria-labelledby="files-heading">
  <div class="file-browser__header">
    <div>
      <h2 id="files-heading"><Icon name="folder" /> {currentPath || 'main'}</h2>
      <nav class="repo-breadcrumbs" aria-label="Repository path">
        <a href="?path=" onclick={(event) => openDirectory('', event)}>root</a>
        {#each currentPath.split('/').filter(Boolean) as segment, index}
          <span aria-hidden="true">/</span>
          <a
            href={`?path=${encodeURIComponent(breadcrumbPath(index))}`}
            onclick={(event) => openDirectory(breadcrumbPath(index), event)}
          >{segment}</a>
        {/each}
      </nav>
    </div>
    <a class="commit-count" href={commitsHref}>{commitCount} commit{commitCount !== 1 ? 's' : ''}</a>
  </div>

  {#if latestCommit}
    <div class="latest-commit">
      <span class="latest-commit__label">Latest commit</span>
      <span class="latest-commit__summary">{latestCommit.summary}</span>
      <a
        class="latest-commit__hash"
        href={`${commitsHref}?revision=${encodeURIComponent(latestCommit.revision)}`}
      >{latestCommit.revision.slice(0, 8)}</a>
    </div>
  {/if}

  {#if status === 'loading'}
    <div class="file-status" role="status">Loading repository content…</div>
  {:else if error}
    <div class="file-status file-status--error" role="alert">
      <p>{error}</p>
      <a href="?path=" onclick={(event) => openDirectory('', event)}>Back to repository root</a>
    </div>
  {:else if selectedFile}
    <div class="file-content">
      <div class="file-content__header">
        <h3>{fileName(selectedFile.path)}</h3>
        <a href={`?path=${encodeURIComponent(currentPath)}`} onclick={(event) => openDirectory(currentPath, event)}>
          Back to directory
        </a>
      </div>
      {#if selectedFile.is_binary && imageMime}
        <div class="image-preview"><img src={rawFileUrl(repoId, selectedFile.path, selectedFile.revision)} alt={`Preview of ${fileName(selectedFile.path)}`} /></div>
      {:else if selectedFile.is_binary}
        <p class="file-status">Binary file cannot be displayed in the browser.</p>
      {:else}
        <div class="file-content__toolbar">
          <span class="file-meta">{selectedFile.path} · {selectedFile.size ?? new TextEncoder().encode(selectedFile.content).length} bytes · {selectedFile.revision.slice(0, 12)}</span>
          <label><input type="checkbox" bind:checked={wrapLines} /> Wrap lines</label>
          <button type="button" onclick={() => copyText(selectedFile?.content ?? '')}>Copy file</button>
          <a href={rawFileUrl(repoId, selectedFile.path, selectedFile.revision)}>Raw</a>
          <a href={rawFileUrl(repoId, selectedFile.path, selectedFile.revision, true)}>Download</a>
          {#if isMarkdown}<div class="file-content__views" role="group" aria-label="File view">
            <button type="button" aria-pressed={!showSource} onclick={() => showSource = false}>Preview</button>
            <button type="button" aria-pressed={showSource} onclick={() => showSource = true}>Source</button>
          </div>{/if}
        </div>
        {#if selectedFile.truncated}
          <p class="file-status">This file is too large to show completely. Download the full file to view the rest.</p>
        {/if}
        {#if isMarkdown && !showSource}
          <MarkdownView source={selectedFile.content} />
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
    <div class="file-list">
      {#each entries as entry}
        <button
          class="file-row"
          type="button"
          onclick={(event) => entry.kind === 'dir' ? openDirectory(entry.path, event) : openFile(entry.path, event)}
        >
          <span class="file-icon"><Icon name={entry.kind === 'dir' ? 'folder' : 'file-text'} /></span>
          <span class="file-name">{fileName(entry.path)}</span>
        </button>
      {/each}
    </div>
  {/if}
</section>

<style>
  :global(.file-browser), :global(.file-content) { overflow: hidden; border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); }
  :global(.file-browser__header), :global(.file-content__header) { display: flex; align-items: center; justify-content: space-between; gap: var(--space-4); padding: var(--space-3) var(--space-4); border-bottom: 1px solid var(--color-line-1); color: var(--color-ink-3); background: var(--color-surface-1); font: var(--type-caption) var(--font-ui); }
  :global(.file-browser__header h2), :global(.file-content__header h3) { display: flex; align-items: center; gap: var(--space-2); margin: 0; color: var(--color-ink-1); font: 500 var(--type-body) var(--font-ui); }
  :global(.repo-breadcrumbs) { display: flex; gap: var(--space-2); margin-top: var(--space-2); font: var(--type-caption) var(--font-mono); }
  :global(.repo-breadcrumbs a), :global(.file-content__header a), :global(.file-status a), :global(.commit-count) { color: var(--color-signal-1); }
  :global(.commit-count) { flex: 0 0 auto; font: var(--type-caption) var(--font-ui); text-decoration: none; }
  :global(.commit-count:hover) { text-decoration: underline; text-underline-offset: var(--space-1); }
  :global(.latest-commit) { display: flex; align-items: center; gap: var(--space-3); min-width: 0; padding: var(--space-2) var(--space-4); border-bottom: 1px solid var(--color-line-1); color: var(--color-ink-2); background: var(--color-surface-2); font: var(--type-caption) var(--font-ui); }
  :global(.latest-commit__label) { flex: 0 0 auto; color: var(--color-ink-3); }
  :global(.latest-commit__summary) { overflow: hidden; color: var(--color-ink-1); font: var(--type-meta) var(--font-ui); text-overflow: ellipsis; white-space: nowrap; }
  :global(.latest-commit__hash) { flex: 0 0 auto; color: var(--color-signal-1); font: var(--type-caption) var(--font-mono); text-decoration: none; }
  :global(.latest-commit__hash:hover) { text-decoration: underline; text-underline-offset: var(--space-1); }
  :global(.file-list), :global(.file-content), :global(.file-status), :global(.file-empty) { background: var(--color-surface-2); }
  :global(.file-row) { display: grid; grid-template-columns: 24px minmax(120px, 1fr); gap: var(--space-3); align-items: center; min-height: 40px; width: 100%; padding: var(--space-2) var(--space-4); border: 0; border-bottom: 1px solid var(--color-line-1); color: var(--color-ink-1); background: transparent; font: var(--type-meta) var(--font-ui); text-align: left; cursor: pointer; }
  :global(.file-row:hover) { background: var(--color-surface-1); }
  :global(.file-row:focus-visible), :global(.repo-breadcrumbs a:focus-visible), :global(.file-content__header a:focus-visible), :global(.file-status a:focus-visible), :global(.commit-count:focus-visible) { outline: 2px solid var(--color-signal-1); outline-offset: 4px; }
  :global(.file-icon) { color: var(--color-signal-1); }
  :global(.file-name) { font-family: var(--font-mono); }
  :global(.file-status), :global(.file-empty) { padding: var(--space-8); color: var(--color-ink-2); }
  :global(.file-status p), :global(.file-empty p) { margin: 0 0 var(--space-3); }
  :global(.file-status--error) { color: var(--color-status-error); }
  :global(.file-content pre) { margin: 0; padding: var(--space-6); overflow-x: auto; color: var(--color-ink-1); background: var(--color-surface-2); font: var(--type-code) var(--font-mono); white-space: pre-wrap; }
  :global(.file-content__toolbar) { display: flex; justify-content: flex-end; padding: var(--space-2) var(--space-4) 0; }
  :global(.file-content__toolbar) { align-items: center; flex-wrap: wrap; gap: var(--space-3); justify-content: flex-start; color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
  :global(.file-meta) { margin-right: auto; }
  :global(.image-preview) { padding: var(--space-6); text-align: center; background: var(--color-surface-2); }
  :global(.image-preview img) { max-width: 100%; max-height: 70vh; object-fit: contain; }
  :global(.file-content__views) { display: flex; gap: var(--space-1); padding: 3px; border: 1px solid var(--color-line-1); border-radius: var(--radius-control); background: var(--color-surface-1); }
  :global(.file-content__views button) { padding: var(--space-1) var(--space-3); border: 0; border-radius: var(--radius-control); color: var(--color-ink-2); background: transparent; font: var(--type-caption) var(--font-ui); cursor: pointer; }
  :global(.file-content__views button[aria-pressed='true']) { color: var(--color-signal-1); background: var(--color-surface-selected); }
  .line-jump { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); padding: var(--space-2) var(--space-4); font: var(--type-caption) var(--font-ui); }
  .line-jump input, .line-jump button { padding: var(--space-1) var(--space-2); border: 1px solid var(--color-line-1); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-1); font: inherit; }
  .line-jump input { width: 7ch; }
  .line-jump button { cursor: pointer; }
  .line-jump [role='alert'] { color: var(--color-status-error); }
  @media (max-width: 640px) { :global(.file-browser__header), :global(.file-content__header) { align-items: flex-start; flex-direction: column; } :global(.file-row) { grid-template-columns: 24px minmax(0, 1fr); } }
</style>
