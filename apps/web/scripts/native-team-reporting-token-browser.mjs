import { chromium, expect, request } from '@playwright/test';

const [origin, width, teamID, repo, slug, other, issue] = process.argv.slice(2);
const browser = await chromium.launch({
  headless: true,
  ...(process.env.SOURCELAB_TEST_CHROMIUM ? { executablePath: process.env.SOURCELAB_TEST_CHROMIUM } : {}),
});
const client = await request.newContext({ baseURL: origin });
try {
  const page = await browser.newPage({ baseURL: origin, viewport: { width: Number(width), height: 840 },
    colorScheme: width === '390' ? 'dark' : 'light' });
  const login = await page.request.post('/api/v1/auth/login', {
    headers: { Origin: origin }, data: { email: 'mirrorowner@example.test', password: 'disposable-strong-password' },
  });
  expect(login.status()).toBe(200);
  await page.goto(`/dashboard/directory?view=team&id=${teamID}`);
  const reportingTab = page.getByRole('button', { name: 'Reporting tokens', exact: true });
  try {
    await reportingTab.click({ timeout: 8000 });
  } catch (reason) {
    const profile = await page.request.get('/api/v1/auth/me');
    const membership = await page.request.get('/api/v1/teams/' + teamID + '/members');
    throw Object.assign(new Error('Team reporting tab unavailable: ' + page.url() + ' / auth ' + profile.status() +
      ' / membership ' + membership.status() + ' / page: ' + (await page.locator('body').innerText()).slice(0, 600)), { cause: reason });
  }
  await expect(page.getByRole('heading', { name: 'Team reporting tokens' })).toBeVisible();
  const heading = Object.freeze({ created: 'Team reporting token issued.', rotated: 'Replacement issued. The previous token is revoked.' });
  const tokenName = `fixture reporting ${width}`;
  await page.getByRole('textbox', { name: 'Token name' }).fill(tokenName);
  await page.getByRole('checkbox', { name: 'Read selected repositories’ issues' }).check();
  await page.getByRole('checkbox', { name: 'List selected repositories' }).check();
  await page.getByRole('searchbox', { name: 'Find repositories' }).fill(slug);
  await page.getByRole('button', { name: 'Find repositories' }).click();
  await page.getByRole('checkbox', { name: new RegExp(`/${slug} \\(private\\)`) }).check();
  await page.getByRole('button', { name: 'Issue token', exact: true }).click();
  await expect(page.getByText(heading.created, { exact: true })).toBeVisible();
  const shown = page.getByRole('textbox', { name: 'New token (shown once)' });
  await expect(shown).toBeVisible();
  const old = await shown.inputValue();
  expect(old.startsWith('sl_team_report_')).toBe(true);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(Number(width));
  await page.getByRole('button', { name: 'Done', exact: true }).click();
  await expect(shown).toHaveCount(0);

  const base = `/api/v1/teams/${teamID}/automation/repos`;
  const proof = (token, path) => client.get(path, { headers: { Authorization: `Bearer ${token}` } });
  const roster = await proof(old, base);
  expect(roster.status()).toBe(200);
  expect((await roster.json()).map(item => item.id)).toEqual([repo]);
  const record = await proof(old, `${base}/${repo}/issues/${issue}`);
  expect(record.status()).toBe(200);
  expect((await record.json()).title).toBe('Selected reporting issue');
  expect((await proof(old, `${base}/${other}/issues`)).status()).toBe(401);
  expect((await proof(old, '/api/v1/auth/me')).status()).toBe(401);

  await page.getByRole('button', { name: `Rotate ${tokenName}`, exact: true }).click();
  await expect(page.getByRole('heading', { name: `Rotate ${tokenName}` })).toBeVisible();
  await page.getByRole('button', { name: 'Issue replacement', exact: true }).click();
  await expect(page.getByText(heading.rotated, { exact: true })).toBeVisible();
  const replacement = await shown.inputValue();
  expect(replacement !== old).toBe(true);
  await page.getByRole('button', { name: 'Done', exact: true }).click();
  expect((await proof(old, base)).status()).toBe(401);
  expect((await proof(replacement, `${base}/${repo}/issues`)).status()).toBe(200);
  await page.getByRole('button', { name: `Remove ${slug} access`, exact: true }).click();
  await page.getByRole('dialog', { name: 'Revoke reporting access' }).getByRole('button', { name: 'Confirm revoke' }).click();
  await expect(page.getByText('Repository access revoked.', { exact: true })).toBeVisible();
  expect((await proof(replacement, `${base}/${repo}/issues`)).status()).toBe(401);
  await page.getByRole('button', { name: `Revoke ${tokenName}`, exact: true }).click();
  await page.getByRole('dialog', { name: 'Revoke reporting access' }).getByRole('button', { name: 'Confirm revoke' }).click();
  await expect(page.getByText('Team reporting token revoked.', { exact: true })).toBeVisible();
  expect((await proof(replacement, base)).status()).toBe(401);
  console.log(`Stock Lore repository read, rotate, remove grant and revoke verified at ${width}px.`);
} finally {
  await client.dispose();
  await browser.close();
}
