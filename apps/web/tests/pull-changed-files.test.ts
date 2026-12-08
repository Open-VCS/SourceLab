import { cleanup, render } from '@testing-library/svelte';
import { afterEach, expect, it } from 'vitest';

import type { CompareFile } from '../src/lib/api/lore';
import PullChangedFiles from '../src/lib/dashboard/PullChangedFiles.svelte';

afterEach(cleanup);

function changedFile(path: string, properties: Partial<CompareFile> = {}): CompareFile {
  return { path, action: 'keep', patch: '', binary: false, additions: 0, deletions: 0, ...properties };
}

const fileHref = (path: string) => `#file-${encodeURIComponent(path)}`;

it('groups changed files by directory with native disclosures and preserves exact link targets', () => {
  const view = render(PullChangedFiles, {
    files: [
      changedFile('README.md', { additions: 2, deletions: 1 }),
      changedFile('assets/images/Logo #1.png', { action: 'add', binary: true }),
      changedFile('docs/handbook/draft.md', { action: 'delete' }),
      changedFile('docs/README.md', { action: 'move' }),
    ],
    fileHref,
  });
  const nav = view.getByRole('navigation', { name: 'Changed files' });
  expect(nav.querySelectorAll('details[open]')).toHaveLength(3);
  expect(nav.querySelector('details summary')?.textContent).toContain('assets/images');
  const logo = view.getByRole('link', { name: /added: logo #1.png binary/i });
  expect(logo.getAttribute('href')).toBe('#file-assets%2Fimages%2FLogo%20%231.png');
  expect(logo.closest('details')?.querySelector('summary')?.textContent).toContain('assets/images');
  expect(view.getByRole('link', { name: /deleted: draft.md/i }).closest('details')?.querySelector('summary')?.textContent).toContain('handbook');
  expect(view.getByRole('link', { name: /moved: readme.md/i }).getAttribute('href')).toBe('#file-docs%2FREADME.md');
  const root = view.getByRole('link', { name: /modified: readme.md 2 added lines 1 deleted lines/i });
  expect(root.getAttribute('href')).toBe('#file-README.md');
  expect(root.closest('details')).toBeNull();
});

it('renders an empty comparison without unusable links', () => {
  const view = render(PullChangedFiles, { files: [], fileHref });
  expect(view.getByText('No changed files.')).toBeTruthy();
  expect(view.queryAllByRole('link')).toHaveLength(0);
});
