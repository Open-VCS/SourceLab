import { readFile, writeFile } from 'node:fs/promises';
import { chromium, expect } from '@playwright/test';

const [origin, width, sourceId, sourceSlug, nativePin, ready, advanced] = process.argv.slice(2);
const visitor = `catalog-reader-${width}`;
const browser = await chromium.launch({
  headless: true,
  ...(process.env.SOURCELAB_TEST_CHROMIUM ? { executablePath: process.env.SOURCELAB_TEST_CHROMIUM } : {}),
});
try {
  const options = { baseURL: origin, viewport: { width: Number(width), height: 840 }, colorScheme: width === '390' ? 'dark' : 'light' };
  const page = await browser.newPage(options);
  const owner = await browser.newPage(options);
  const signedIn = await page.request.post('/api/v1/auth/register', {
    headers: { Origin: origin },
    data: { username: visitor, email: `${visitor}@example.test`, password: 'disposable-strong-password' },
  });
  expect(signedIn.status()).toBe(201);
  const ownerSignedIn = await owner.request.post('/api/v1/auth/login', {
    headers: { Origin: origin },
    data: { email: 'mirrorowner@example.test', password: 'disposable-strong-password' },
  });
  expect(ownerSignedIn.status()).toBe(200);

  const name = page.getByRole('textbox', { name: /^Repository name/ });
  const create = page.getByRole('button', { name: 'Create repository', exact: true });
  const dialog = page.getByRole('dialog', { name: 'Choose a repository template' });
  const chosen = page.getByRole('link', { name: `mirrorowner/${sourceSlug}`, exact: true });
  async function selectTemplate() {
    await page.getByRole('button', { name: 'Browse templates' }).click();
    const search = dialog.getByRole('searchbox', { name: 'Search public templates' });
    await expect(search).toBeFocused();
    await search.fill(`mirrorowner/${sourceSlug}`);
    await search.press('Enter');
    const choice = dialog.getByRole('button', { name: `mirrorowner/${sourceSlug}`, exact: true });
    await choice.click();
    await expect(dialog).toHaveCount(0);
    await expect(chosen).toBeVisible();
  }
  const submitted = () => page.waitForResponse(r => r.request().method() === 'POST' && /\/projects\/[^/]+\/repos$/.test(r.url()));

  // Preserve the source Code page shortcut as well as the new discovery flow.
  await page.goto(`/mirrorowner/${sourceSlug}`);
  await page.getByRole('link', { name: 'Use template', exact: true }).click();
  await expect(chosen).toBeVisible();
  expect(new URL(page.url()).searchParams.get('template')).toBe(sourceId);

  await page.goto('/repositories/new');
  await name.fill('verified copy');
  await page.getByRole('combobox', { name: 'Repository visibility' }).selectOption('private');
  const selection = page.waitForResponse(r => new URL(r.url()).pathname === `/api/v1/repos/${sourceId}/template`);
  await selectTemplate();
  expect((await (await selection).json()).revision).toBe(nativePin);
  await expect(page.getByText(nativePin.slice(0, 12), { exact: true })).toBeVisible();
  await writeFile(ready, 'selected', { mode: 0o600 });
  // Wait for Go to advance the real source branch. The browser must submit
  // the existing pin, never re-resolve to the new branch head at submit.
  await expect.poll(async () => readFile(advanced, 'utf8').catch(() => ''), { timeout: 25000 }).toBe('advanced');
  const copied = submitted();
  await create.click();
  const response = await copied;
  expect(response.status(), await response.text()).toBe(201);
  expect(response.request().postDataJSON().template.revision).toBe(nativePin);
  const destination = await response.json();
  expect(destination.id).not.toBe(sourceId);
  expect(destination.visibility).toBe('private');
  await expect(page).toHaveURL(new RegExp(`/${visitor}/verified-copy$`));
  const readme = await page.request.get(`/api/v1/repos/${destination.id}/raw?path=README.md`);
  expect(readme.status()).toBe(200);
  expect(await readme.text()).toBe('The pinned starter contents.\n');

  await page.goto('/repositories/new');
  await name.fill('regular repository');
  await selectTemplate();
  await owner.goto(`/mirrorowner/${sourceSlug}/settings`);
  await owner.getByRole('checkbox', { name: 'Share as a template' }).uncheck();
  await owner.getByRole('button', { name: 'Save template sharing' }).click();
  await expect(owner.getByText('Changes saved.', { exact: true })).toBeVisible();
  const stale = submitted();
  await create.click();
  expect((await stale).status()).toBe(409);
  await expect(page.getByRole('alert')).toContainText('template sharing changed');
  const nowAbsent = await page.request.get(`/api/v1/repository-templates?q=${sourceSlug}`);
  expect(await nowAbsent.json()).toEqual({ items: [], next_after: null });
  await page.getByRole('button', { name: 'Create without this template' }).click();
  await expect(name).toHaveValue('regular repository');
  await page.getByRole('checkbox', { name: /^Add a README/ }).check();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(Number(width));
  const ordinary = submitted();
  await create.click();
  const ordinaryResponse = await ordinary;
  expect(ordinaryResponse.status(), await ordinaryResponse.text()).toBe(201);
  expect(ordinaryResponse.request().postDataJSON()).not.toHaveProperty('template');
  await expect(page).toHaveURL(new RegExp(`/${visitor}/regular-repository$`));
  console.log(`Stock Lore: exact old revision copied after branch advanced; revoked selection blocked; ordinary creation passed at ${width}px.`);
} finally {
  await browser.close();
}
