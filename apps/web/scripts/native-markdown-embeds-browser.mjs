import assert from 'node:assert/strict';
import { chromium, expect } from '@playwright/test';

const [origin, variant] = process.argv.slice(2);
const realNetwork = process.env.VERSIONLAB_TEST_EMBED_PROVIDER_NETWORK === '1' && variant === 'desktop';
const mainRoute = '/api/v1/markdown-embeds';
const video = 'jNQXAC9IVRw';
const design = 'nrPSsILSYjesyc5UHjYYa4';
const youtube = 'https://www.youtube-nocookie.com';
const figma = 'https://embed.figma.com';
const browser = await chromium.launch({
  ...(process.env.VERSIONLAB_TEST_CHROMIUM ? { executablePath: process.env.VERSIONLAB_TEST_CHROMIUM } : {}),
  ...(realNetwork && process.env.https_proxy ? { proxy: { server: process.env.https_proxy, bypass: 'localhost,127.0.0.1' } } : {}),
});
try {
  const context = await browser.newContext({
    baseURL: origin,
    viewport: variant === 'mobile' ? { width: 390, height: 850 } : { width: 1440, height: 920 },
    colorScheme: variant === 'mobile' ? 'dark' : 'light',
    ignoreHTTPSErrors: realNetwork,
  });
  const page = await context.newPage();
  const providerRequests = [];
  page.on('request', (req) => {
    if ([youtube, figma].includes(new URL(req.url()).origin) && req.isNavigationRequest()) {
      providerRequests.push(req);
    }
  });
  let unsafeRequests = 0;
  await context.route('https://media.invalid/**', (route) => {
    unsafeRequests++;
    return route.abort('blockedbyclient');
  });
  const redirects = new Map();
  if (realNetwork) {
    page.on('requestfailed', (request) => {
      if (request.isNavigationRequest()) console.log(`Frame navigation failure: ${request.url()}: ${request.failure()?.errorText}`);
    });
    page.on('framenavigated', (frame) => { if (frame.parentFrame()) console.log(`Frame navigated: ${frame.url()}`); });
  } else {
    // Playwright routes intercept only the first request in a redirect chain.
    // Ask the real server to authorize the frame (without following its
    // redirect) and substitute an inert page. Live provider tests below
    // separately exercise actual cross-origin framing and referrers.
    await context.route(`${origin}${mainRoute}/*/*/*`, async (route) => {
      const permission = await route.fetch({ maxRedirects: 0 });
      const destination = permission.headers().location;
      if (permission.status() !== 307 || !destination) return route.fulfill({ response: permission });
      redirects.set(destination, permission.headers()['referrer-policy']);
      return route.fulfill({ contentType: 'text/html', body: '<h1>Stand-in provider document</h1>' });
    });
  }
  const created = await context.request.post('/api/v1/auth/register', { headers: { Origin: origin }, data: {
    email: 'embed-test@example.test', username: 'embed-test', password: 'disposable-embed-test-passphrase',
  } });
  assert.equal(created.status(), 201, await created.text());
  const csrf = (await context.cookies()).find((cookie) => cookie.name === 'versionlab_csrf')?.value;
  assert.ok(csrf);
  const profile = await context.request.put('/api/v1/user/profile', {
    headers: { Origin: origin, 'X-CSRF-Token': csrf },
    data: {
      display_name: 'Embed verification', bio: '', published: false,
      readme: [
        `[Watch the video](https://www.youtube.com/watch?v=${video}&t=60)`,
        `[Open design](https://www.figma.com/design/${design}?node-id=1-2)`,
        `Inline [extra video](https://youtu.be/${video}) stays a link.`,
        '<iframe src="https://media.invalid/raw"></iframe>',
        '![External image](https://media.invalid/picture.png)',
      ].join('\n\n'),
    },
  });
  assert.equal(profile.status(), 200, await profile.text());

  async function openProfile(allowed) {
    const response = await page.goto('/@me');
    assert.ok(response);
    assert.match(response.headers()['content-security-policy'] ?? '', /^frame-src 'self'/);
    await expect(page.getByRole('region', { name: 'Profile README' })).toBeVisible();
    const permissions = await context.request.get(mainRoute);
    assert.equal(permissions.status(), 200);
    assert.deepEqual(await permissions.json(), allowed);
    await expect(page.getByRole('link', { name: 'Watch the video' })).toBeVisible();
    await expect(page.getByRole('link', { name: 'Open design' })).toBeVisible();
    await expect(page.locator('iframe, img[src*="media.invalid"]')).toHaveCount(0);
  }
  await openProfile({ youtube: false, figma: false });
  await expect(page.getByRole('button', { name: 'Load YouTube video' })).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Load Figma preview' })).toHaveCount(0);
  assert.equal(providerRequests.length, 0);
  const settings = () => page.goto('/admin/settings?section=markdown_embeds');
  async function save() {
    await page.getByRole('button', { name: 'Save changes', exact: true }).click();
    await expect(page.getByText('Configuration saved and applied.')).toBeVisible();
  }
  await settings();
  await page.getByRole('checkbox', { name: 'Enable embedded content' }).check();
  await page.getByRole('checkbox', { name: 'YouTube', exact: true }).check();
  await page.getByRole('checkbox', { name: 'Figma', exact: true }).check();
  await save();
  await openProfile({ youtube: true, figma: true });
  await expect(page.getByRole('button', { name: 'Load YouTube video' })).toHaveCount(1);
  await expect(page.getByRole('button', { name: 'Load Figma preview' })).toHaveCount(1);
  assert.equal(providerRequests.length, 0);

  await page.getByRole('button', { name: 'Load YouTube video' }).click();
  const yt = page.locator('iframe[title="Embedded YouTube video"]');
  await expect(yt).toHaveAttribute('src', `${mainRoute}/youtube/video/${video}`);
  await expect(yt).toHaveAttribute('sandbox', 'allow-scripts allow-same-origin');
  await expect(yt).toHaveAttribute('referrerpolicy', 'strict-origin');
  const dimensions = await yt.boundingBox();
  assert.ok(dimensions && dimensions.width >= 200 && dimensions.height >= 200, `YouTube requires 200×200: ${JSON.stringify(dimensions)}`);
  if (realNetwork) {
    await expect(yt.contentFrame().getByRole('link', { name: 'Me at the zoo', exact: true })).toBeVisible({ timeout: 65000 });
    await expect(yt.contentFrame().getByRole('button', { name: 'Play video', exact: true })).toBeVisible({ timeout: 20000 });
  } else {
    await expect(yt.contentFrame().getByRole('heading', { name: 'Stand-in provider document' })).toBeVisible();
  }
  await page.getByRole('button', { name: 'Close YouTube video' }).click();
  await expect(yt).toHaveCount(0);
  if (realNetwork) {
    const ytReferrer = await providerRequests.find((req) => req.url().startsWith(youtube))?.headerValue('referer');
    assert.equal(ytReferrer, `${origin}/`);
  } else assert.equal(redirects.get(`${youtube}/embed/${video}`), 'strict-origin');

  await page.getByRole('button', { name: 'Load Figma preview' }).click();
  const frame = page.locator('iframe[title="Embedded Figma preview"]');
  await expect(frame).toHaveAttribute('src', `${mainRoute}/figma/design/${design}`);
  await expect(frame).toHaveAttribute('referrerpolicy', 'no-referrer');
  if (realNetwork) {
    await expect(frame.contentFrame().getByText('Embed Kit 2.0 examples', { exact: true })).toBeVisible({ timeout: 65000 });
  } else {
    await expect(frame.contentFrame().getByRole('heading', { name: 'Stand-in provider document' })).toBeVisible();
  }
  if (realNetwork) {
    const figmaReferrer = await providerRequests.find((req) => req.url().startsWith(figma))?.headerValue('referer');
    assert.equal(figmaReferrer, null);
  } else assert.equal(redirects.get(`${figma}/design/${design}?embed-host=versionlab`), 'no-referrer');
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
  await page.getByRole('button', { name: 'Close Figma preview' }).click();
  await expect(frame).toHaveCount(0);

  await settings();
  await page.getByRole('checkbox', { name: 'YouTube', exact: true }).uncheck();
  await save();
  const denied = await context.request.get(`${mainRoute}/youtube/video/${video}`, { maxRedirects: 0 });
  assert.equal(denied.status(), 404);
  await openProfile({ youtube: false, figma: true });
  await expect(page.getByRole('button', { name: 'Load YouTube video' })).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Load Figma preview' })).toHaveCount(1);
  assert.equal(unsafeRequests, 0, 'Raw Markdown attempted an unsafe browser request');
  console.log(`Verified VersionLab Markdown embed toggles, consent, referrer isolation and layout at ${variant}${realNetwork ? ' using both live providers' : ' using isolated provider fixtures'}.`);
} finally {
  await browser.close();
}
