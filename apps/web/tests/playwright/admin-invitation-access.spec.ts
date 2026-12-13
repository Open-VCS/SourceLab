import { expect, test } from '@playwright/test';

const invite = {
  id: '00000000-0000-4000-8000-000000000003',
  email: 'invitee@example.test',
  status: 'active',
  created_unix: 1_750_000_000,
  expires_unix: 2_000_000_000,
};

for (const [width, denial] of [[390, 401], [1440, 403]] as const) {
  test(`production surface: invitations clear displayed data after an access denial at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 850 });
    await page.emulateMedia({ colorScheme: width === 390 ? 'dark' : 'light' });
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: {
      user: { id: '00000000-0000-4000-8000-000000000001', username: 'operator', email: 'operator@example.test', is_admin: true },
    } }));
    await page.route('**/api/v1/instance', (route) => route.fulfill({ json: {
      name: 'SourceLab', allow_public_registration: true, default_repository_visibility: 'private',
    } }));
    let problem = 0;
    await page.route('**/api/v1/admin/registration-invitations**', (route) => {
      if (route.request().method() === 'POST') {
        return route.fulfill({ status: 201, json: { ...invite, code: 'a'.repeat(43) } });
      }
      if (problem) {
        return route.fulfill({ status: problem, json: {
          error: problem === 503 ? 'Service temporarily unavailable' : 'Administration access lost',
        } });
      }
      return route.fulfill({ json: {
        items: [invite], invitations_enabled: true, public_registration: false, next_before: invite.id,
      } });
    });

    await page.goto('/admin/invitations');
    const rows = page.getByRole('list', { name: 'Registration invitations' });
    const code = page.getByRole('textbox', { name: 'Invitation code' });
    const refresh = page.getByRole('button', { name: 'Refresh invitations' });
    await expect(rows.getByText(invite.email)).toBeVisible();
    await page.getByRole('textbox', { name: 'Invitee’s email' }).fill(invite.email);
    await page.getByRole('button', { name: 'Create invitation' }).click();
    await expect(code).toHaveValue('a'.repeat(43));
    await expect(refresh).toBeEnabled();

    problem = 503;
    await refresh.click();
    await expect(page.getByRole('alert')).toHaveText('Service temporarily unavailable');
    await expect(code).toHaveCount(1);
    await expect(rows).toHaveCount(1);

    problem = denial;
    if (denial === 401) {
      await page.getByRole('button', { name: 'Load older invitations' }).click();
    } else {
      await page.getByRole('button', { name: 'Revoke invitation', exact: true }).click();
      await page.getByRole('button', { name: 'Confirm revocation' }).click();
    }
    await expect(page.getByRole('alert')).toHaveText('Administration access lost');
    await expect(code).toHaveCount(0);
    await expect(rows).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Load older invitations' })).toHaveCount(0);

    problem = 0;
    await refresh.click();
    await expect(rows.getByText(invite.email)).toBeVisible();
    await expect(code).toHaveCount(0);
  });
}
