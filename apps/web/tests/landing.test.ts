import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';

const source = readFileSync('src/routes/+page.svelte', 'utf8');

describe('landing page contract', () => {
  it('keeps one centered proposition and real navigation CTAs', () => {
    expect((source.match(/<h1\b/g) ?? []).length).toBe(1);
    expect(source).toContain('class="hero__content"');
    expect(source).toContain('href="/explore"');
    expect(source).toContain('href="/sign-in"');
    expect(source).toContain('href="/register"');
  });

  it('tells the truthful SourceLab story with capabilities and a closing CTA', () => {
    expect(source).toContain('class="capability-band"');
    expect((source.match(/class="feature feature--/g) ?? []).length).toBeGreaterThanOrEqual(3);
    expect(source).toContain('class="closing"');
    expect(source).toContain('Begin where the record begins.');
    expect(source).toContain('Lore-first forge');
    expect(source).toContain('one SourceLab application');
  });

  it('does not present fake product data or operational checks', () => {
    for (const forbidden of ['sample', 'illustrative', 'preview-001', 'RuntimeStatus', '/health', '/ready', 'landingPreviewFixture']) {
      expect(source).not.toContain(forbidden);
    }
    expect(source).not.toContain('repository__');
    expect(source).not.toContain('role="tablist"');
  });
});
