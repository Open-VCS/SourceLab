import { fileURLToPath } from 'node:url';
import { render } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import BrandMark from '../src/lib/components/BrandMark.svelte';
import Icon from '../src/lib/components/Icon.svelte';
import { iconNames } from '../src/lib/components/icon';
import { readFileSync } from 'node:fs';

describe('BrandMark', () => {
  it('exposes a named brand and hides decorative SVG paths', () => {
    const { container, getByText } = render(BrandMark);
    expect(getByText('SourceLab')).toBeTruthy();
    expect(container.querySelector('svg')?.getAttribute('aria-hidden')).toBe('true');
  });

  it('references only declared design tokens in its scoped styles', () => {
    const readSource = (path: string) => readFileSync(fileURLToPath(new URL(path, import.meta.url)), 'utf8');
    const componentSource = readSource('../src/lib/components/BrandMark.svelte');
    const appCss = readSource('../src/app.css');
    const designContract = readSource('../../../DESIGN.md');
    const declared = new Set([
      ...appCss.matchAll(/(--[\w-]+)\s*:/g),
      ...designContract.matchAll(/`(--[\w-]+)`/g),
    ].map(([, token]) => token));
    const scopedStyles = componentSource.match(/<style>[\s\S]*?<\/style>/)?.[0] ?? '';
    const references = [...scopedStyles.matchAll(/var\((--[\w-]+)/g)].map(([, token]) => token);

    expect(references.length).toBeGreaterThan(0);
    expect(references.every((token) => declared.has(token))).toBe(true);
  });

  it('uses the resolved root route instead of a hardcoded href', () => {
    const { container } = render(BrandMark);
    expect(container.querySelector('a')?.getAttribute('href')).toBe('/');
    expect(readFileSync('src/lib/components/BrandMark.svelte', 'utf8')).toContain(
      "import { resolve } from '$app/paths';",
    );
  });
});

describe('Icon', () => {
  it('renders every finite icon name as an accessible decorative SVG', () => {
    for (const name of iconNames) {
      const { container } = render(Icon, { name });
      expect(container.querySelector('svg')?.getAttribute('aria-hidden')).toBe('true');
    }
  });

  it('exposes a labeled icon as an image without aria-hidden', () => {
    const { container } = render(Icon, { name: 'search', label: 'Search repositories' });
    const icon = container.querySelector('svg');
    expect(icon?.getAttribute('role')).toBe('img');
    expect(icon?.getAttribute('aria-label')).toBe('Search repositories');
    expect(icon?.hasAttribute('aria-hidden')).toBe(false);
  });

  it('includes neutral folder and file-text icons', () => {
    expect(iconNames).toEqual(expect.arrayContaining(['file-text', 'folder']));
    for (const name of ['file-text', 'folder'] as const) {
      const { container } = render(Icon, { name });
      expect(container.querySelector('svg path')).toBeTruthy();
      expect(container.querySelector('svg')?.getAttribute('aria-hidden')).toBe('true');
    }
  });
});

describe('personal preferences navigation', () => {
  it('links account settings to the personal preferences route', () => {
    const source = readFileSync('src/lib/dashboard/DashboardSidebar.svelte', 'utf8');
    expect(source).toContain('href="/@me/preferences"');
    expect(source).not.toContain('<button class="icon-button" type="button" aria-label="Account settings">');
  });

  it('defines the authenticated Lore token states and controls', () => {
    const source = readFileSync('src/routes/@me/preferences/+page.svelte', 'utf8');
    expect(source).toContain('export const prerender = false;');
    expect(source).toContain('<h1 id="preferences-title">Preferences</h1>');
    expect(source).toContain('Copy token');
    expect(source).toContain('Regenerate');
    expect(source).toContain('aria-live="polite"');
  });
});
