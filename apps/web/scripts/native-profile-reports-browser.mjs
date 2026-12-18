import assert from 'node:assert/strict';
import { chromium, expect as baseExpect } from '@playwright/test';

const [origin] = process.argv.slice(2);
const expect = baseExpect.configure({ timeout: 12_000 });
const browser = await chromium.launch({
  args: ['--no-sandbox'],
  ...(process.env.SOURCELAB_TEST_CHROMIUM
    ? { executablePath: process.env.SOURCELAB_TEST_CHROMIUM }
    : {}),
});
const password = 'disposable-profile-report-fixture';
const headers = { Origin: origin };
const profile = '/users/target/profile';
const adminQueue = '/admin/repository-reports';
const adminAPI = '/api/v1/admin/repository-reports';
const reportReason = 'Please review this public profile with the repository report workflow.';
const latest = '/api/v1/users/target/profile/report';

async function register(page, username) {
  const res = await page.request.post(`${origin}/api/v1/auth/register`, {
    headers,
    data: { email: `${username}@fixture.test`, password, username },
  });
  assert.equal(res.status(), 201, await res.text());
}

async function publish(target, published) {
  const csrf = (await target.context().cookies()).find((cookie) => cookie.name === 'sourcelab_csrf');
  assert.ok(csrf);
  const response = await target.request.put(`${origin}/api/v1/user/profile`, {
    headers: { ...headers, 'X-CSRF-Token': csrf.value },
    data: { display_name: 'Target profile', bio: '', readme: '', published },
  });
  assert.ok(response.ok(), await response.text());
}

try {
  const target = await browser.newPage();
  const admin = await browser.newPage();
  await register(admin, 'moderator');
  await admin.close();
  await register(target, 'target');
  for (const [width, colorScheme, outcome] of [[1440, 'light', 'Resolved'], [390, 'dark', 'Dismissed']]) {
    const member = await browser.newPage({ viewport: { width, height: 850 }, colorScheme });
    const moderator = await browser.newPage({ viewport: { width, height: 850 }, colorScheme });
    const login = await moderator.request.post(`${origin}/api/v1/auth/login`, {
      headers, data: { email: 'moderator@fixture.test', password },
    });
    assert.equal(login.status(), 200, await login.text());
    const reporter = `reporter-${width}`;
    await register(member, reporter);
    await publish(target, false);
    await member.goto(origin + profile);
    await expect(member.getByRole('heading', { name: 'Profile not found' })).toBeVisible();
    await expect(member.getByRole('link', { name: 'Report profile' })).toHaveCount(0);
    await member.goto(`${origin}${profile}/report`);
    await expect(member.getByRole('alert')).toHaveText('This profile is unavailable.');
    assert.equal((await member.request.get(`${origin}${adminAPI}?target=profile`)).status(), 403);

    await publish(target, true);
    const csrfDenied = await member.request.post(origin + latest, {
      headers, data: { category: 'abuse', reason: reportReason },
    });
    assert.equal(csrfDenied.status(), 401, await csrfDenied.text());
    await member.goto(origin + profile);
    await member.getByRole('link', { name: 'Report profile', exact: true }).click();
    await expect(member.getByRole('heading', { name: 'Report profile', exact: true })).toBeVisible();
    await member.getByLabel('Category').selectOption('abuse');
    await member.getByLabel('Reason').fill(reportReason);
    const submitted = member.waitForResponse((r) => r.url() === origin + latest && r.request().method() === 'POST');
    await member.getByRole('button', { name: 'Submit report' }).click();
    assert.equal((await submitted).status(), 204);
    await expect(member.getByRole('heading', { name: 'Report submitted' })).toBeVisible();
    assert.equal(await member.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);

    await moderator.goto(origin + adminQueue);
    await expect(moderator.getByRole('heading', { name: 'Abuse reports', exact: true })).toBeVisible();
    await moderator.getByLabel('Report target').selectOption('repository');
    await expect(moderator.getByText('No open reports.')).toBeVisible();
    await moderator.getByLabel('Report target').selectOption('profile');
    await expect(moderator.getByRole('heading', { name: '@target', exact: true })).toBeVisible();
    await expect(moderator.getByText(reportReason, { exact: true })).toBeVisible();
    const listing = await moderator.request.get(`${origin}${adminAPI}?target=profile`);
    const listingText = await listing.text();
    assert.equal(listing.status(), 200);
    assert.ok(!listingText.includes(reporter));
    assert.ok(!listingText.includes('reporter_id'));
    assert.ok(!listingText.includes('resolved_by_username'));
    await moderator.getByRole('button', { name: outcome === 'Resolved' ? 'Mark resolved' : 'Dismiss', exact: true }).click();
    await moderator.getByRole('button', { name: outcome === 'Resolved' ? 'Confirm resolution' : 'Confirm dismissal' }).click();
    await expect(moderator.getByText('No open reports.')).toBeVisible();
    await moderator.getByRole('button', { name: outcome, exact: true }).click();
    await expect(moderator.getByRole('heading', { name: '@target', exact: true })).toBeVisible();
    await expect(moderator.getByText('Reviewed by @moderator', { exact: true })).toBeVisible();
    await expect(moderator.getByText(reporter, { exact: false })).toHaveCount(0);
    assert.equal((await member.request.get(`${origin}${adminAPI}?target=profile&status=${outcome.toLowerCase()}`)).status(), 403);
    assert.equal(await moderator.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
    assert.equal((await moderator.request.get(`${origin}/api/v1/users/target/profile`)).status(), 200);
    await moderator.getByLabel('Report target').selectOption('repository');
    await moderator.getByRole('button', { name: 'Resolved', exact: true }).click();
    await expect(moderator.getByRole('heading', { name: 'example/historical', exact: true })).toBeVisible();
    await expect(moderator.getByText('Reviewer unavailable', { exact: true })).toBeVisible();
    await moderator.getByLabel('Report target').selectOption('all');
    await expect(moderator.getByRole('heading', { name: '@target', exact: true })).toBeVisible();
    await expect(moderator.getByRole('heading', { name: 'example/historical', exact: true })).toBeVisible();
    await expect(moderator.getByText('Reviewed by @moderator', { exact: true })).toBeVisible();
    await expect(moderator.getByText('Reviewer unavailable', { exact: true })).toBeVisible();
    console.log(`Public profile report submission and private triage passed at ${width}px ${colorScheme}.`);
    await member.close();
    await moderator.close();
  }
  await target.close();
} finally {
  await browser.close();
}
