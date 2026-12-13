import { test as base, type Request } from '@playwright/test';
import { previewResponse } from './preview-api';

export { expect, type BrowserContext, type Locator, type Page, type Request, type Route } from '@playwright/test';

function isAPIPath(path: string) {
  return path === '/api' || path.startsWith('/api/') || path === '/health' || path === '/ready';
}

export const test = base.extend<{ guardNetwork: void }>({
  guardNetwork: [async ({ context, baseURL }, use, info) => {
    const problems = new Set<string>();
    const blocked = new WeakSet<Request>();
    const origin = new URL(baseURL ?? 'http://127.0.0.1:4173').origin;
    const requestKey = (request: Request) => {
      const url = new URL(request.url());
      return `${request.method()} ${url.pathname}`;
    };
    if (info.project.name === 'preview') {
      // Per-page test routes take precedence. Anything else must match a
      // documented baseline mock; a missing mock never reaches Vite's backend.
      await context.route((url) => url.origin === origin && isAPIPath(url.pathname), async (route) => {
        const result = previewResponse(route.request().method(), new URL(route.request().url()), () => route.request().postDataJSON());
        if (result) {
          await route.fulfill(result);
          return;
        }
        problems.add(`Unmocked preview API: ${requestKey(route.request())}`);
        blocked.add(route.request());
        await route.abort('blockedbyclient');
      });
    }

    const onFailure = (request: Request) => {
      const error = request.failure()?.errorText;
      const url = new URL(request.url());
      // These are deliberate application cancellations (e.g. navigation).
      // A request our missing-mock guard blocked is already recorded above.
      if (!error || error === 'net::ERR_ABORTED' || blocked.has(request)) return;
      problems.add(`Network error: ${requestKey(request)} (${url.origin}, ${error})`);
    };
    context.on('requestfailed', onFailure);
    try {
      await use();
    } finally {
      context.off('requestfailed', onFailure);
    }
    if (problems.size) throw new Error([...problems].join('\n'));
  }, { auto: true }],
});
