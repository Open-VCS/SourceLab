import { expect, type Page, test } from './fixture';
import { themeToken } from './theme-token';

const repoId = '00000000-0000-4000-8000-000000000042';
const revision = 'abcdef0123456789';

const mockSourceFile = async (page: Page, syntax = false): Promise<void> => {
  await page.route('**/api/v1/auth/me', (route) =>
    route.fulfill({
      json: {
        user: {
          id: '00000000-0000-4000-8000-000000000001',
          username: 'alice',
          email: 'alice@example.com',
        },
      },
    }),
  );
  await page.route('**/api/v1/repos/by-path/alice/demo', (route) =>
    route.fulfill({
      json: {
        id: repoId,
        project_id: '00000000-0000-4000-8000-000000000043',
        slug: 'demo',
        owner: 'alice',
        description: '',
        archived: false,
        issues_enabled: true,
        pulls_enabled: true,
        lore_remote_url: null,
        visibility: 'public',
        provisioning_state: 'active',
        lore_remote_name: 'demo',
        created_at: '2026-07-23T00:00:00Z',
      },
    }),
  );
  await page.route(`**/api/v1/repos/${repoId}/tree**`, (route) =>
    route.fulfill({ json: {
      revision,
      entries: [{ path: 'guide.md', kind: 'file' }, ...(syntax ? [{ path: 'main.js', kind: 'file' }] : [])],
    } }),
  );
  await page.route(`**/api/v1/repos/${repoId}/history**`, (route) =>
    route.fulfill({
      json: {
        entries: [],
        has_more: false,
        total: 0,
      },
    }),
  );
  await page.route(`**/api/v1/repos/${repoId}/readme`, (route) =>
    route.fulfill({ status: 404, json: {} }),
  );
  await page.route(`**/api/v1/repos/${repoId}/permissions`, (route) =>
    route.fulfill({ status: 403, json: {} }),
  );
  await page.route(`**/api/v1/repos/${repoId}/file?**`, (route) => {
    const path = new URL(route.request().url()).searchParams.get('path') ?? 'guide.md';
    if (syntax) {
      const content = ['/* comment', 'const still inside */', 'const constraint = "<img src=x>";'].join('\n');
      const markdown = ['# Guide', '', '~~~js', content, '~~~'].join('\n');
      return route.fulfill({ json: { path, content: path.endsWith('.md') ? markdown : content, is_binary: false, revision } });
    }
    return route.fulfill({
      json: {
        path: 'guide.md',
        content: Array.from({ length: 160 }, (_, index) => {
          if (index === 11) return 'Line 12: example[match]';
          if (index === 157) return 'Line 158: EXAMPLE[MATCH]';
          return `Line ${index + 1}`;
        }).join('\n'),
        is_binary: false,
        revision,
      },
    });
  });
};

test('production surface jumps to a source line and restores Markdown range links', async ({
  page,
}) => {
  await mockSourceFile(page);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/alice/demo?file=guide.md');
  await expect(
    page.getByRole('button', { name: 'Preview', exact: true }),
  ).toHaveAttribute('aria-pressed', 'true');
  await page.getByRole('button', { name: 'Source', exact: true }).click();
  const input = page.getByRole('textbox', { name: 'Go to line' });
  await input.fill('161');
  await input.press('Enter');
  await expect(
    page.getByRole('alert').filter({ hasText: 'Enter a line' }),
  ).toHaveText('Enter a line from 1 to 160.');
  expect(new URL(page.url()).searchParams.has('line')).toBe(false);

  await input.fill('140');
  await input.press('Enter');
  const selectedLine = page.getByRole('button', {
    name: 'Select line 140',
    exact: true,
  });
  await expect(selectedLine).toBeFocused();
  await expect(selectedLine).toBeInViewport();
  await expect(selectedLine).toHaveAttribute('aria-pressed', 'true');
  expect(new URL(page.url()).searchParams.get('revision')).toBe(revision);
  expect(new URL(page.url()).hash).toBe('#L140');

  await page
    .getByRole('button', { name: 'Select line 143', exact: true })
    .click({ modifiers: ['Shift'] });
  await expect(page).toHaveURL(/#L140-L143$/);
  await page.reload();
  await expect(
    page.getByRole('button', { name: 'Source', exact: true }),
  ).toHaveAttribute('aria-pressed', 'true');
  await expect(selectedLine).toBeInViewport();
  await expect(
    page.getByRole('button', { name: 'Select line 143', exact: true }),
  ).toHaveAttribute('aria-pressed', 'true');
  await expect(
    page.getByRole('button', { name: 'Select line 144', exact: true }),
  ).toHaveAttribute('aria-pressed', 'false');
});

test('production surface finds literal text without changing the selected line link', async ({
  page,
}) => {
  await mockSourceFile(page);
  await page.goto('/alice/demo?file=guide.md');
  await expect(
    page.getByRole('search', { name: 'Find in this file' }),
  ).toHaveCount(0);
  await page.getByRole('button', { name: 'Source', exact: true }).click();
  await page
    .getByRole('button', { name: 'Select line 1', exact: true })
    .click();
  const originalLink = page.url();
  const search = page.getByRole('search', { name: 'Find in this file' });
  const input = search.getByRole('searchbox', { name: 'Find in file' });
  const status = search.getByRole('status');
  const next = search.getByRole('button', { name: 'Next match' });
  const previous = search.getByRole('button', { name: 'Previous match' });
  await expect(next).toBeDisabled();
  await input.fill('[match]');
  await expect(status).toHaveText('2 matching lines');
  await input.press('Enter');
  await expect(input).toBeFocused();
  await expect(status).toHaveText('1 of 2 matching lines, line 12');
  await previous.click();
  await expect(status).toHaveText('2 of 2 matching lines, line 158');
  const active = page.getByRole('button', {
    name: 'Select line 158',
    exact: true,
  });
  await expect(active).toHaveAttribute('aria-current', 'true');
  await expect(active).toBeInViewport();
  await next.click();
  await expect(status).toHaveText('1 of 2 matching lines, line 12');
  await expect(page).toHaveURL(originalLink);
  await expect(
    page.getByRole('button', { name: 'Select line 1', exact: true }),
  ).toHaveAttribute('aria-pressed', 'true');

  await input.fill('no such text');
  await expect(status).toHaveText('No matches in visible source.');
  await expect(next).toBeDisabled();
  await expect(previous).toBeDisabled();
  await expect(page.locator('.code-view [aria-current]')).toHaveCount(0);
});


for (const [width, colorScheme] of [[390, 'dark'], [1440, 'light']] as const) {
  test(`production surface highlights repository source and Markdown fences at ${width}px in ${colorScheme}`, async ({ page }) => {
    await mockSourceFile(page, true);
    await page.setViewportSize({ width, height: 844 });
    await page.emulateMedia({ colorScheme });
    await page.goto('/alice/demo?file=main.js');
    await expect(page.locator('#L2 .hljs-comment')).toHaveText('const still inside */');
    const keyword = page.locator('#L3 .hljs-keyword');
    await expect(keyword).toHaveText('const');
    await expect(keyword).toHaveCSS('color', await themeToken(page, 'color', '--color-signal-1'));
    await expect(page.locator('#L3 code')).toHaveText('const constraint = "<img src=x>";');
    await expect(page.locator('.code-view img')).toHaveCount(0);
    await page.getByRole('button', { name: 'Select line 3', exact: true }).click();
    await expect(page).toHaveURL(/#L3$/);
    await page.goto('/alice/demo?file=guide.md');
    await expect(page.locator('.markdown-body pre .hljs-keyword')).toHaveText('const');
    await expect(page.locator('.markdown-body img')).toHaveCount(0);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
  });
}
