import assert from 'node:assert/strict';
import test from 'node:test';
import { devEndpoints } from './dev-endpoints.mjs';

for (const port of ['8080', '18080']) {
  test(`Lore uses the API on ${port} before Vite starts`, () => {
    const env = devEndpoints(port, '5173');
    const backend = `http://127.0.0.1:${port}`;
    assert.equal(env.SOURCELAB_PUBLIC_URL, 'http://127.0.0.1:5173');
    assert.equal(env.SOURCELAB_LORE_AUTH_DISCOVERY_ISSUER, backend);
    assert.equal(env.SOURCELAB_LORE_AUTH_ISSUER, backend);
    assert.equal(env.SOURCELAB_LORE_AUTH_URL, backend);
    assert.equal(env.SOURCELAB_LORE_AUTH_JWKS_URL, backend + '/.well-known/jwks.json');
  });
}

// Run against just dev with SOURCELAB_TEST_DEV_LIVE=1 and the same SOURCELAB_API_BIND.
test('live dev discovery, signing keys and Vite', { skip: process.env.SOURCELAB_TEST_DEV_LIVE !== '1' }, async () => {
  const apiPort = process.env.SOURCELAB_API_BIND?.split(':')[1] || '8080';
  const api = devEndpoints(apiPort, '5173').SOURCELAB_LORE_AUTH_DISCOVERY_ISSUER;
  async function get(url) {
    const response = await fetch(url, { redirect: 'error', signal: AbortSignal.timeout(5000) });
    assert.equal(response.status, 200, url);
    return response;
  }
  const ready = await (await get(api + '/ready')).json();
  const proxied = await (await get('http://127.0.0.1:5173/ready')).json();
  assert.deepEqual(proxied, ready);
  const discovery = await (await get(api + '/.well-known/openid-configuration')).json();
  assert.equal(discovery.issuer, api);
  assert.equal(discovery.jwks_uri, api + '/.well-known/jwks.json');
  const jwks = await (await get(discovery.jwks_uri)).json();
  assert.ok(jwks.keys.length > 0);
  const web = await get("http://127.0.0.1:5173/");
  assert.match(web.headers.get("content-type"), /^text\/html/);
  const client = await get("http://127.0.0.1:5173/@vite/client");
  assert.match(client.headers.get("content-type"), /javascript/);
});
