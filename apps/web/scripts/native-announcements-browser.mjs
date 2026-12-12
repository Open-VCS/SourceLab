import assert from 'node:assert/strict';
import { chromium, expect as baseExpect } from '@playwright/test';

const [origin] = process.argv.slice(2);
const expect = baseExpect.configure({ timeout: 12_000 });
const browser = await chromium.launch({
  args: ['--no-sandbox'],
  ...(process.env.VERSIONLAB_TEST_CHROMIUM ? { executablePath: process.env.VERSIONLAB_TEST_CHROMIUM } : {}),
});
const credential = (username) => ({
  email: `${username}@example.test`,
  password: 'disposable-announcement-test-password',
});
const auth = (page, action, username) => page.request.post(`${origin}/api/v1/auth/${action}`, {
  headers: { Origin: origin }, data: { username, ...credential(username) },
});
try {
  const desktop = await browser.newPage({ viewport: { width: 1440, height: 900 }, colorScheme: 'light' });
  const mobile = await browser.newPage({ viewport: { width: 390, height: 820 }, colorScheme: 'dark' });
  const guest = await browser.newPage();

  for (const [page, username] of [[desktop, 'announcements-admin'], [mobile, 'announcements-member']]) {
    const response = await auth(page, 'register', username);
    assert.equal(response.status(), 201, await response.text());
  }
  const alerts = (page) => page.getByRole('region', { name: /^(Information|Warning|Critical) announcement$/ });

  await desktop.goto(`${origin}/admin/settings`);
  await desktop.getByRole('link', { name: 'Announcements', exact: true }).click();
  await expect(desktop.getByRole('heading', { name: 'Announcements', exact: true })).toBeVisible();
  const post = async (title, message, publicAudience) => {
    await desktop.getByLabel('Title', { exact: true }).fill(title);
    await desktop.getByLabel('Message', { exact: true }).fill(message);
    if (publicAudience) await desktop.getByLabel('Audience', { exact: true }).selectOption('public');
    await expect(desktop.getByRole('heading', { name: 'Banner preview' })).toBeVisible();
    await desktop.getByRole('button', { name: 'Publish announcement' }).click();
    await expect(desktop.getByRole('status').filter({ hasText: 'Announcement published.' })).toBeVisible();
  };
  await post('Scheduled maintenance notice', 'Public <script>shown as text</script>', true);
  await post('Internal build queue', 'Signed-in members only.', false);
  await mobile.goto(`${origin}/admin/announcements`);
  await expect(mobile.getByRole('alert')).toContainText('Only an instance administrator');
  await expect(alerts(mobile)).toHaveCount(2);
  const forbidden = await mobile.request.get(`${origin}/api/v1/admin/announcements`);
  assert.equal(forbidden.status(), 403);

  await guest.goto(origin);
  await expect(alerts(guest)).toHaveCount(1);
  await expect(alerts(guest)).toContainText('Public <script>shown as text</script>');
  await expect(guest.locator('script').filter({ hasText: 'shown as text' })).toHaveCount(0);
  const publicResponse = await guest.request.get(`${origin}/api/v1/instance/announcements`);
  assert.equal(publicResponse.headers()['cache-control'], 'private, no-store');
  assert.ok(!(await publicResponse.text()).includes('Internal build queue'));
  await guest.getByRole('button', { name: 'Dismiss announcement: Scheduled maintenance notice' }).click();
  await guest.reload();
  await expect(alerts(guest)).toHaveCount(0);

  await desktop.getByRole('button', { name: 'Edit Scheduled maintenance notice' }).click();
  await desktop.getByLabel('Message', { exact: true }).fill('Revised timing.');
  await desktop.getByRole('button', { name: 'Save changes' }).click();
  await expect(desktop.getByRole('status').filter({ hasText: 'Announcement updated.' })).toBeVisible();
  await guest.reload();
  await expect(alerts(guest)).toContainText('Revised timing.');
  await desktop.getByRole('button', { name: 'Remove Scheduled maintenance notice' }).click();
  await desktop.getByRole('button', { name: 'Confirm removal of Scheduled maintenance notice' }).click();
  await expect(desktop.getByRole('status').filter({ hasText: 'Announcement removed.' })).toBeVisible();
  await guest.reload();
  await expect(alerts(guest)).toHaveCount(0);

  const login = await auth(mobile, 'login', 'announcements-admin');
  assert.equal(login.status(), 200, await login.text());
  await mobile.reload();
  await expect(mobile.getByRole('button', { name: 'Publish announcement' })).toBeVisible();
  for (const page of [desktop, mobile]) {
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
  }
  console.log('Real web banner, admin CRUD, public/session visibility, dismissal and mobile layout verified.');
} finally {
  await browser.close();
}
