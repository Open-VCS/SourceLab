import { expect, test } from '@playwright/test';

const repository = '/river/aurora';
const issues = `${repository}/issues`;
const issue = '10000000-0000-4000-8000-000000000002';
const pages = [
  {
    path: issues,
    loading: 'Loading issues…',
    title: 'Issues unavailable',
    href: repository,
    link: 'Back to repository',
  },
  {
    path: `${issues}/new`,
    loading: 'Loading…',
    title: 'Repository unavailable',
    href: issues,
    link: 'Back to issues',
  },
  {
    path: `${issues}/${issue}`,
    loading: 'Loading issue…',
    title: 'Issue unavailable',
    href: issues,
    link: 'Back to issues',
  },
] as const;

for (const [width, colorScheme] of [
  [390, 'dark'],
  [1440, 'light'],
] as const) {
  test(`production surface preserves shared issue-route loading and error states at ${width}px`, async ({
    page,
  }, info) => {
    test.skip(
      info.project.name !== 'preview',
      'The browser test intercepts API responses.',
    );
    await page.setViewportSize({ width, height: 800 });
    await page.emulateMedia({ colorScheme });
    await page.route('**/api/v1/auth/me', (route) =>
      route.fulfill({
        json: {
          user: { id: issue, username: 'river', email: 'river@example.test' },
        },
      }),
    );
    for (const scenario of pages) {
      let releaseRequest!: () => void;
      const blocked = new Promise<void>((resolve) => {
        releaseRequest = resolve;
      });
      const message = 'Repository is temporarily unavailable.';
      const path = `**/api/v1/repos/by-path${repository}`;
      await page.route(path, async (route) => {
        await blocked;
        return route.fulfill({ status: 503, json: { error: message } });
      });
      try {
        await page.goto(scenario.path);
        const status = page
          .getByRole('status')
          .filter({ hasText: scenario.loading });
        await expect(status).toHaveText(scenario.loading);
        await expect(status).toHaveCSS('min-height', '400px');
        await expect(status).toHaveCSS('place-items', 'center');
      } finally {
        releaseRequest();
      }
      const alert = page.getByRole('alert').filter({ hasText: message });
      await expect(
        alert.getByRole('heading', { name: scenario.title }),
      ).toBeVisible();
      await expect(
        alert.getByRole('link', { name: scenario.link }),
      ).toHaveAttribute('href', scenario.href);
      await expect(alert).toHaveCSS('min-height', '400px');
      await expect(alert).toHaveCSS('text-align', 'center');
      expect(
        await page.evaluate(() => document.documentElement.scrollWidth),
      ).toBe(width);
      await page.unroute(path);
    }
  });
}
