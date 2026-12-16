<script lang="ts">
  import { tick } from 'svelte';
  import type { RelativeMarkdownLink } from '$lib/markdown';
  import MarkdownView from './MarkdownView.svelte';

  type Props = {
    value?: string;
    label: string;
    placeholder?: string;
    rows?: number;
    disabled?: boolean;
    required?: boolean;
    maxlength?: number;
    preview?: boolean;
    previewLabel?: string;
    help?: string;
    relativeLink?: RelativeMarkdownLink;
  };

  let {
    value = $bindable(''), label, placeholder, rows = 9, disabled = false, relativeLink,
    required = false, maxlength, preview = $bindable(false), previewLabel,
    help = 'Markdown supported',
  }: Props = $props();
  const id = $props.id();
  let field = $state<HTMLTextAreaElement>();
  let overLimitDraft = $state<string>();

  export async function focus() {
    preview = false;
    await tick();
    field?.focus();
  }

  const actions = [
    { label: 'Bold', icon: 'B', prefix: '**', suffix: '**', example: 'bold' },
    { label: 'Italic', icon: 'I', prefix: '*', suffix: '*', example: 'italic' },
    { label: 'Strikethrough', icon: 'S̶', prefix: '~~', suffix: '~~', example: 'struck out' },
    { label: 'Heading', icon: 'H', prefix: '## ', suffix: '', example: 'Heading', block: true },
    { label: 'Quote', icon: '❝', prefix: '> ', suffix: '', example: 'Quote', block: true },
    { label: 'Bullet list', icon: '•', prefix: '- ', suffix: '', example: 'List item', block: true },
    { label: 'Inline code', icon: '</>', prefix: '`', suffix: '`', example: 'code' },
    { label: 'Code block', icon: '{ }', prefix: '```\n', suffix: '\n```', example: 'code', block: true },
    { label: 'Link', icon: '↗', prefix: '[', suffix: '](https://example.com)', example: 'Link text' },
    { label: 'Table', icon: '▦', prefix: '| ', suffix: ' | Column 2 |\n| --- | --- |\n| Cell | Cell |', example: 'Column 1', block: true },
  ];

  async function apply(action: (typeof actions)[number]): Promise<void> {
    if (!field || disabled) return;
    const { selectionStart: start, selectionEnd: end } = field;
    const selection = value.slice(start, end) || action.example;
    const before = action.block && start > 0 && value[start - 1] !== '\n' ? '\n' : '';
    const after = action.block && end < value.length && value[end] !== '\n' ? '\n' : '';
    const inside = start + before.length + action.prefix.length;
    const next = value.slice(0, start) + before + action.prefix + selection + action.suffix + after + value.slice(end);
    if (maxlength !== undefined && next.length > maxlength) {
      overLimitDraft = value;
      return;
    }
    overLimitDraft = undefined;
    value = next;
    await tick();
    field?.focus();
    field?.setSelectionRange(inside, inside + selection.length);
  }
</script>

<div class="composer">
  <label for={id}>{label}</label>
  <div class="editor">
    <div class="editor-header">
      <button type="button" aria-pressed={preview} title={preview ? 'Return to writing' : 'Preview Markdown'}
        onclick={() => { if (preview) void focus(); else preview = true; }}>Preview</button>
      {#if !preview}
        <fieldset class="formatting" aria-label={`${label} formatting`}>
          {#each actions as action (action.label)}
            <button type="button" title={action.label} aria-label={action.label} {disabled}
              onpointerdown={(event) => event.preventDefault()}
              onclick={() => { void apply(action); }}>
              {action.icon}
            </button>
          {/each}
        </fieldset>
      {/if}
    </div>
    <textarea {id} bind:this={field} bind:value {rows} {placeholder} {disabled} {required} {maxlength}
      aria-describedby={`${id}-help`} oninput={() => { overLimitDraft = undefined; }} hidden={preview}></textarea>
    {#if preview}
      <section class="preview" aria-label={previewLabel ?? `${label} preview`}>
        {#if value.trim()}
          <MarkdownView source={value} compact {relativeLink} />
        {:else}
          <p>Nothing to preview yet.</p>
        {/if}
      </section>
    {/if}
  </div>
  <small id={`${id}-help`}>{help}</small>
  {#if overLimitDraft === value && !preview}<small role="alert">Shorten the text before adding formatting.</small>{/if}
</div>

<style>
  .composer { display: grid; gap: var(--space-2); min-width: 0; }
  label { color: var(--color-ink-1); font: 600 var(--type-meta) var(--font-ui); }
  small { color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  small[role="alert"] { color: var(--color-status-error); }
  .editor { min-width: 0; border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-1); }
  .editor-header, .formatting { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-1); }
  fieldset { min-width: 0; margin: 0; padding: 0; border: 0; }
  .editor-header { padding: var(--space-1); border-bottom: var(--border-width) solid var(--color-line-1); justify-content: space-between; }
  button { min-height: 34px; min-width: 32px; padding: 0 var(--space-2); border: 0; border-radius: var(--radius-control); background: transparent; color: var(--color-ink-2); font: 650 var(--type-caption) var(--font-ui); cursor: pointer; }
  button:hover, button[aria-pressed="true"] { color: var(--color-signal-1); background: var(--color-surface-selected); }
  button:disabled { cursor: not-allowed; opacity: .5; }
  .formatting button { font-family: var(--font-mono); }
  textarea, .preview { box-sizing: border-box; width: 100%; min-width: 0; margin: 0; padding: var(--space-3); }
  textarea { display: block; border: 0; resize: vertical; background: transparent; color: var(--color-ink-1); font: var(--type-body) var(--font-mono); }
  textarea[hidden] { display: none; }
  .preview { min-height: 9rem; color: var(--color-ink-3); overflow-wrap: anywhere; }
  .preview p { margin: 0; }
  @media (max-width: 640px) { textarea { max-height: 32dvh; } }
  button:focus-visible, textarea:focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: -2px; }
</style>
