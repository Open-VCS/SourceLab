import { render } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import BrandMark from '../src/lib/components/BrandMark.svelte';
import Icon from '../src/lib/components/Icon.svelte';
import { iconNames } from '../src/lib/components/icon';

describe('BrandMark', () => {
  it('exposes a named brand and hides decorative SVG paths', () => {
    const { container, getByText } = render(BrandMark);
    expect(getByText('SourceLab')).toBeTruthy();
    expect(container.querySelector('svg')?.getAttribute('aria-hidden')).toBe('true');
  });
});

describe('Icon', () => {
  it('renders every finite icon name as an accessible decorative SVG', () => {
    for (const name of iconNames) {
      const { container } = render(Icon, { name });
      expect(container.querySelector('svg')?.getAttribute('aria-hidden')).toBe('true');
    }
  });
});
