import { expect, test } from '@playwright/test';
import { z } from 'zod';

const manifestSchema = z.object({
  id: z.string(),
  name: z.string(),
  short_name: z.string(),
  start_url: z.string(),
  scope: z.string(),
  display: z.string(),
  icons: z.array(z.object({ src: z.string(), sizes: z.string(), type: z.string() })),
});

test('production surface advertises an instance-scoped web app on nested pages', async ({ page, request }) => {
  await page.goto('/example/project/commits');
  const manifest = page.locator('link[rel="manifest"]');
  await expect(manifest).toHaveCount(1);

  const manifestURL = await manifest.evaluate((link: HTMLLinkElement) => link.href);
  expect(new URL(manifestURL).pathname).toBe('/manifest.webmanifest');
  const response = await request.get(manifestURL);
  expect(response.ok()).toBe(true);
  const data = manifestSchema.parse(await response.json());
  expect(data).toMatchObject({
    name: 'VersionLab',
    short_name: 'VersionLab',
    display: 'standalone',
    icons: [
      { sizes: '192x192', type: 'image/png' },
      { sizes: '512x512', type: 'image/png' },
    ],
  });

  const instanceURL = new URL('/', page.url()).href;
  for (const field of [data.id, data.start_url, data.scope]) {
    expect(new URL(field, manifestURL).href).toBe(instanceURL);
  }
  for (const icon of data.icons) {
    const iconResponse = await request.get(new URL(icon.src, manifestURL).href);
    expect(iconResponse.ok()).toBe(true);
    expect(iconResponse.headers()['content-type']).toMatch(/^image\/png\b/);
    const body = await iconResponse.body();
    const size = Number(icon.sizes.split('x')[0]);
    expect(body.readUInt32BE(16)).toBe(size);
    expect(body.readUInt32BE(20)).toBe(size);
  }

  const faviconURL = await page
    .locator('link[rel="icon"]')
    .evaluate((link: HTMLLinkElement) => link.href);
  const favicon = await request.get(faviconURL);
  expect(favicon.ok()).toBe(true);
  expect(favicon.headers()['content-type']).toMatch(/^image\/svg\+xml\b/);
});
