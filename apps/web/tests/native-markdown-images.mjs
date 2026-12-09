import assert from 'node:assert/strict';
import { chromium } from '@playwright/test';

const [origin, pin] = process.argv.slice(2);
assert.ok(origin && /^[0-9a-f]{64}$/.test(pin));
const browser = await chromium.launch();
try {
  const page = await browser.newPage({ viewport: { width: 390, height: 850 } });
  let external = 0;
  await page.route('https://example.invalid/**', (route) => {
    external++;
    return route.abort();
  });
  const url = new URL('/owner/native-merge', origin);
  const readme = page.getByRole('region', { name: 'README.md' });
  const load = async () => {
    await page.goto(url.toString());
    await readme.getByRole('heading', { name: 'Pinned illustrations' }).waitFor();
    await readme.getByText('<b>Literal HTML example</b>', { exact: true }).waitFor();
  };
  await load();
  for (const alt of ['Architecture', 'Brand']) {
    const image = readme.getByRole('img', { name: alt, exact: true });
    await image.waitFor();
    const source = new URL(await image.getAttribute('src'), origin);
    assert.equal(source.origin, origin);
    assert.equal(source.searchParams.get('revision'), pin);
    assert.equal(source.searchParams.get('preview'), 'markdown');
    await page.waitForFunction((name) =>
      [...document.images].some((img) => img.alt === name && img.complete && img.naturalWidth > 0), alt);
  }
  assert.equal(await readme.getByRole('img', { name: 'External image' }).count(), 0);
  assert.equal(external, 0);
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), 390);
  assert.equal((await page.request.post(new URL('/fixture/disable-raster', origin).toString())).status(), 204);
  await load();
  await readme.getByText('Architecture', { exact: true }).waitFor();
  assert.equal(await readme.getByRole('img', { name: 'Architecture' }).count(), 0);
  console.log('Native README: SVG and PNG rendered at 390px; no external requests; opt-out preserved.');
} finally {
  await browser.close();
}
