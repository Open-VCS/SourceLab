import { describe, expect, it } from 'vitest';
import source from '../src/routes/@me/preferences/+page.svelte?raw';

// jsdom does not perform layout, so a rendered-node assertion cannot detect
// overflow. Guard the CSS contract that keeps the unbreakable JWT and command
// lines inside their grid parents instead.
const styleBlock = source.slice(source.indexOf('<style>'), source.indexOf('</style>'));

const ruleBody = (selector: string): string => {
  const escaped = selector.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  const match = styleBlock.match(new RegExp(`${escaped}\\s*\\{([^}]*)\\}`));
  if (!match?.[1]) throw new Error(`Missing CSS rule for ${selector}`);
  return match[1];
};

describe('preferences token reveal overflow containment', () => {
  it('lets the reveal grid shrink below the intrinsic width of the token', () => {
    expect(ruleBody('.token-reveal')).toContain(
      'grid-template-columns: minmax(0, 1fr)',
    );
    expect(ruleBody('.token-reveal > *')).toContain('min-width: 0');
  });

  it('contains the instruction list and its items', () => {
    expect(ruleBody('.token-instructions ol')).toContain(
      'grid-template-columns: minmax(0, 1fr)',
    );
    expect(ruleBody('.token-instructions ol')).toContain('min-width: 0');
    expect(ruleBody('.token-instructions li')).toContain('min-width: 0');
  });

  it('wraps long command lines within the card', () => {
    const command = ruleBody('.command-line');
    expect(command).toContain('box-sizing: border-box');
    expect(command).toContain('max-width: 100%');
    expect(command).toContain('overflow-wrap: anywhere');
    expect(command).toContain('white-space: pre-wrap');
  });

  it('wraps the full token textarea within the card', () => {
    const value = ruleBody('.token-value');
    expect(value).toContain('max-width: 100%');
    expect(value).toContain('overflow-wrap: anywhere');
    expect(value).toContain('white-space: pre-wrap');
  });
});
