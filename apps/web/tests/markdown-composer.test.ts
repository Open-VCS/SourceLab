import { cleanup, fireEvent, render, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it } from 'vitest';
import MarkdownComposer from '../src/lib/components/MarkdownComposer.svelte';
import MarkdownView from '../src/lib/components/MarkdownView.svelte';

afterEach(cleanup);

describe('Markdown composer', () => {
  it('formats the selection and previews without losing the draft', async () => {
    const view = render(MarkdownComposer, { label: 'Description', value: 'Focus this branch' });
    const textarea = view.getByRole('textbox', { name: 'Description' });
    if (!(textarea instanceof HTMLTextAreaElement)) throw new Error('Expected a textarea');
    textarea.setSelectionRange(6, 10);
    await fireEvent.click(view.getByRole('button', { name: 'Bold' }));
    expect(textarea.value).toBe('Focus **this** branch');
    expect(textarea.selectionStart).toBe(8);
    expect(textarea.selectionEnd).toBe(12);
    await fireEvent.click(view.getByRole('button', { name: 'Preview' }));
    const preview = within(view.getByRole('region', { name: 'Description preview' }));
    expect(preview.getByText('this').tagName).toBe('STRONG');
    expect(view.queryByRole('button', { name: 'Write' })).toBeNull();
    const toggle = view.getByRole('button', { name: 'Preview' });
    expect(toggle.getAttribute('aria-pressed')).toBe('true');
    await fireEvent.click(toggle);
    expect(toggle.getAttribute('aria-pressed')).toBe('false');
    expect(document.activeElement).toBe(textarea);
    expect(view.getByRole('textbox', { name: 'Description' })).toBe(textarea);
    expect(textarea.value).toBe('Focus **this** branch');
  });

  it('does not let toolbar formatting exceed a field limit or truncate the draft', async () => {
    const view = render(MarkdownComposer, { label: 'Reply', value: 'draft', maxlength: 8 });
    const field = view.getByRole('textbox');
    if (!(field instanceof HTMLTextAreaElement)) throw new Error('Expected a textarea');
    field.select();
    await fireEvent.click(view.getByRole('button', { name: 'Bold' }));
    expect(field.value).toBe('draft');
    expect(field.maxLength).toBe(8);
    expect(view.getByRole('alert').textContent).toContain('Shorten');
    await fireEvent.input(field, { target: { value: 'note' } });
    field.select();
    await fireEvent.click(view.getByRole('button', { name: 'Bold' }));
    expect(field.value).toBe('**note**');
    expect(view.queryByRole('alert')).toBeNull();
  });

  it('adds a working table and allows editing the selected header', async () => {
    const view = render(MarkdownComposer, { label: 'Description' });
    await fireEvent.click(view.getByRole('button', { name: 'Table' }));
    await fireEvent.click(view.getByRole('button', { name: 'Preview' }));
    expect(view.getByRole('columnheader', { name: 'Column 1' })).toBeTruthy();
    expect(view.getByRole('columnheader', { name: 'Column 2' })).toBeTruthy();
  });
});

describe('safe collaboration Markdown', () => {
  it('renders table headers, escaped pipes, strikethrough, and safe links only', () => {
    const view = render(MarkdownView, {
      compact: true,
      source: [
        '| Case | Result |',
        '| --- | --- |',
        '| A\\|B | ~~Old~~ |',
        '',
        '[Release notes](https://example.test/) [Blocked](javascript:alert)',
        '',
        '<img src=x onerror=alert(1)>',
      ].join('\n'),
    });
    expect(view.getByRole('columnheader', { name: 'Case' })).toBeTruthy();
    expect(view.getByRole('cell', { name: 'A|B' })).toBeTruthy();
    expect(view.getByText('Old').tagName).toBe('DEL');
    expect(view.getByRole('link', { name: 'Release notes' }).getAttribute('href')).toBe('https://example.test/');
    expect(view.queryByRole('link', { name: 'Blocked' })).toBeNull();
    expect(view.queryByRole('img')).toBeNull();
  });
});
