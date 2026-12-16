<script lang="ts">
  import type { Snippet } from 'svelte';
  import type { CompareFile } from '$lib/api/lore';
  import Icon from '$lib/components/Icon.svelte';

  type Props = {
    files: readonly CompareFile[];
    fileHref: (path: string) => string;
    reviewControl?: Snippet<[string]>;
    selectFile?: (path: string) => void;
  };

  type Directory = {
    directories: Map<string, Directory>;
    files: { file: CompareFile; name: string }[];
  };

  let { files, fileHref, reviewControl, selectFile }: Props = $props();
  const statuses = { add: 'Added', delete: 'Deleted', keep: 'Modified', move: 'Moved' } as const;
  const directory = (): Directory => ({ directories: new Map(), files: [] });

  // Build the tree once per comparison. Do not scan neighbouring files or
  // inspect patches to render the navigation.
  function group(source: readonly CompareFile[]): Directory {
    const root = directory();
    for (const file of source) {
      const path = file.path.split('/');
      const name = path.pop() || file.path;
      let current = root;
      for (const segment of path) {
        let child = current.directories.get(segment);
        if (!child) {
          child = directory();
          current.directories.set(segment, child);
        }
        current = child;
      }
      current.files.push({ file, name });
    }
    return root;
  }

  function collapseSingleChild(name: string, node: Directory) {
    let label = name;
    let contents = node;
    while (contents.files.length === 0 && contents.directories.size === 1) {
      const [segment, child] = contents.directories.entries().next().value ?? [];
      if (!segment || !child) break;
      label += `/${segment}`;
      contents = child;
    }
    return { label, contents };
  }

  const tree = $derived(group(files));
</script>

<nav aria-label="Changed files" class="changed-files">
  <div class="title">
    <strong>Changed files</strong>
    <span>{files.length}</span>
  </div>
  {#if files.length}
    {@render fileList(tree, 0)}
  {:else}
    <p>No changed files.</p>
  {/if}
</nav>

{#snippet fileList(node: Directory, depth: number)}
  <ul class:indent={depth > 0 && depth <= 3}>
    {#each node.directories as [name, child] (name)}
      {@const folder = collapseSingleChild(name, child)}
      <li>
        <details open>
          <summary title={folder.label}>
            <Icon name="chevron-down" />
            <Icon name="folder" />
            <span class="entry-name">{folder.label}</span>
          </summary>
          {@render fileList(folder.contents, depth + 1)}
        </details>
      </li>
    {/each}
    {#each node.files as { file, name } (file.path)}
      <li class="file-entry">
        <a href={fileHref(file.path)} title={file.path} onclick={(event) => {
          if (!event.metaKey && !event.ctrlKey && !event.altKey && !event.shiftKey && event.button === 0) selectFile?.(file.path);
        }}>
          <span class="file-status" data-action={file.action} title={statuses[file.action]}>
            <span aria-hidden="true">{file.action === 'move' ? '↪' : statuses[file.action][0]}</span>
            <span class="sr-only">{statuses[file.action]}:</span>
          </span>
          <span class="entry-name">{name}</span>
          {#if file.binary}
            <span class="metrics">Binary</span>
          {:else if file.additions || file.deletions}
            <span class="metrics">
              {#if file.additions}<span class="additions"><span class="sr-only">{file.additions} added lines</span><span aria-hidden="true">+{file.additions}</span></span>{/if}
              {#if file.deletions}<span class="deletions"><span class="sr-only">{file.deletions} deleted lines</span><span aria-hidden="true">−{file.deletions}</span></span>{/if}
            </span>
          {/if}
        </a>
        {#if reviewControl}{@render reviewControl(file.path)}{/if}
      </li>
    {/each}
  </ul>
{/snippet}

<style>
  .changed-files { min-width: 0; padding: var(--space-2); }
  .title { display: flex; justify-content: space-between; align-items: center; gap: var(--space-2); padding: var(--space-1) var(--space-1) var(--space-2); color: var(--color-ink-1); }
  .title span { font: var(--type-caption) var(--font-mono); color: var(--color-ink-2); }
  ul { list-style: none; margin: 0; padding: 0; }
  .indent { margin-inline-start: var(--space-2); border-inline-start: var(--border-width) solid var(--color-line-1); }
  summary, a { display: flex; align-items: center; gap: var(--space-1); padding: var(--space-1); min-height: 32px; border-radius: var(--radius-control); color: var(--color-ink-1); font: var(--type-meta) var(--font-ui); }
  summary { list-style: none; cursor: pointer; }
  summary::-webkit-details-marker { display: none; }
  summary :global(.icon) { width: 1rem; height: 1rem; flex: none; color: var(--color-ink-2); }
  details:not([open]) > summary :global(.icon:first-child) { transform: rotate(-90deg); }
  .file-entry { display: flex; align-items: center; gap: var(--space-1); border-radius: var(--radius-control); }
  a { flex: 1; min-width: 0; text-decoration: none; }
  .file-entry:hover, .file-entry:focus-within, summary:hover { background: var(--color-surface-3); }
  .entry-name { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .sr-only { position: absolute; inline-size: 1px; block-size: 1px; white-space: nowrap; clip-path: inset(50%); overflow: hidden; }
  .file-status { display: grid; place-items: center; color: var(--color-ink-2); width: 1.05rem; flex: 0 0 1.05rem; font: var(--type-caption) var(--font-mono); }
  .file-status[data-action='add'], .additions { color: var(--color-diff-add); }
  .file-status[data-action='delete'], .deletions { color: var(--color-status-error); }
  .file-status[data-action='move'] { color: var(--color-status-info); }
  .metrics { display: flex; flex: none; white-space: nowrap; gap: var(--space-1); margin-inline-start: auto; color: var(--color-ink-2); font: var(--type-caption) var(--font-mono); }
  p { margin: 0; padding: var(--space-2); color: var(--color-ink-2); }

  @media (max-width: 640px) {
    summary, a { min-height: 44px; }
  }
</style>
