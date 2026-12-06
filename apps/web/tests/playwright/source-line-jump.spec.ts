import { expect, test } from '@playwright/test';

const repoId = '00000000-0000-4000-8000-000000000042';
const revision = 'abcdef0123456789';

test('production surface jumps to a source line and restores Markdown range links', async ({
  page,
}) => {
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
  await page.route(`**/api/v1/repos/${repoId}/file?**`, (route) =>
    route.fulfill({
      json: {
        path: 'guide.md',
        content: Array.from(
          { length: 160 },
          (_, index) => `Line ${index + 1}`,
        ).join('\n'),
        is_binary: false,
        revision,
      },
    }),
  );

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
