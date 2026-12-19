import { expect, type Page, test } from './fixture';
import { previewCatalog } from './preview-api';

const id = '10000000-0000-4000-8000-000000000011';
const owner = '10000000-0000-4000-8000-000000000012';
const main = 'a'.repeat(32);
const feature = 'b'.repeat(32);
const before = 'c'.repeat(64);
const after = 'd'.repeat(64);
const nonPublic = 'e'.repeat(64);
const originPath = '/river/aurora';
const apiPath = '/api/v1/repos/' + id;

type Read = { resource: string; branch: string | null; revision: string | null };
async function publicCodeFixture(page: Page, signedIn: boolean, startCold = false, unborn = false) {
  let warm = !startCold;
  let denied = false;
  let revision = before;
  const reads: Read[] = [];
  const visiblePush = Promise.withResolvers<void>();
  const receivedWatch = Promise.withResolvers<void>();
  const catalogReread = Promise.withResolvers<void>();
  let sent = false;
  let catalogReads = 0;
  await page.route('**/api/v1/auth/me', route => signedIn
    ? route.fulfill({ json: { user: { id: owner, username: 'river', email: 'river@example.test' } } })
    : route.fulfill({ status: 401, json: { error: 'Not signed in' } }));
  await page.route('**/api/v1/repos/by-path' + originPath, route => route.fulfill({ json: {
    id, project_id: owner, owner: 'river', slug: 'aurora', visibility: 'public',
    description: '', archived: false, issues_enabled: true, pulls_enabled: true, public_code_cache: true,
    provisioning_state: 'active', lore_remote_name: 'river/aurora', lore_remote_url: null, created_at: '2026-12-07T12:00:00Z',
  } }));
  const branches = () => [
    { id: main, name: 'main', category: 'default', revision, current: true },
    { id: feature, name: 'feature', category: 'shared', revision, current: false },
  ];
  await page.route(url => url.pathname.startsWith(apiPath + '/'), async route => {
    const url = new URL(route.request().url());
    const resource = url.pathname.slice(apiPath.length + 1);
    const branch = url.searchParams.get('code_branch');
    const pin = url.searchParams.get('revision');
    if (resource === 'permissions') {
      expect(branch).toBeNull();
      return route.fulfill({ json: { can_view: true, can_write: true, can_admin: false, can_create_issue: true, archived: false, issues_enabled: true, pulls_enabled: true } });
    }
    if (resource.includes('/file-lock')) return route.fulfill({ status: 404, json: { error: 'No locks' } });
    if (/^branches\/[a-f0-9]{32}\/updates$/.test(resource)) {
      expect(signedIn).toBe(true);
      expect(branch).toBeNull();
      receivedWatch.resolve();
      if (sent) return route.fulfill({ status: 204 });
      sent = true;
      await visiblePush.promise;
      return route.fulfill({ json: { cursor: '10000000-0000-4000-8000-000000000013',
        branch: { id: resource.split('/')[1], name: 'Observed branch', category: 'shared', revision: nonPublic, current: false } } });
    }
    if (!['branches','branch-catalog','tree','history','readme','file','languages','last-changes','raw'].includes(resource)) return route.fallback();
    reads.push({ resource, branch, revision: pin });
    if (resource === 'branches') return route.fulfill({ json: { branches: branches() } });
    if (resource === 'branch-catalog') {
      if (++catalogReads >= 2) catalogReread.resolve();
      if (denied) return route.fulfill({ status: 404, json: { error: 'This public branch is unavailable.' } });
      if (!warm) return route.fulfill({ status: 503, json: { error: 'Public repository content is being prepared. Try again shortly.' } });
      return route.fulfill({ json: { branches: unborn ? branches().filter(({ id }) => id !== (branch === 'default' ? main : branch)) : branches(), default_id: main, can_publish: signedIn, push_updates: signedIn, unborn } });
    }
    if (unborn && branch) {
      if (resource === 'tree') return route.fulfill({ json: { entries: [], revision: '' } });
      if (resource === 'history') return route.fulfill({ json: { entries: [], has_more: false, total: 0 } });
      if (resource === 'readme') return route.fulfill({ status: 404, json: { error: 'README not found' } });
    }
    const verified = pin ?? revision;
    if (branch && pin && pin !== revision) return route.fulfill({ status: 409, json: { error: 'Public branch advanced. Reopen this file.' } });
    const dir = url.searchParams.get('path') ?? '';
    const filename = verified === after ? 'after.txt' : 'before.txt';
    switch (resource) {
      case 'tree': return route.fulfill({ json: {
        entries: dir ? [{ path: dir + '/' + filename, kind: 'file' }] : [{path:'src',kind:'dir'}, {path:filename,kind:'file'}],
        revision: verified, verified_revision: verified,
      } });
      case 'history': return route.fulfill({ json: { entries:[{revision:verified,summary:verified === after ? 'Latest public state' : 'Initial public state'}],has_more:false,total:1 } });
      case 'readme': return route.fulfill({ json: { content:'# ' + (dir ? 'Folder' : 'Root') + ' public README', path:dir ? dir+'/README.md' : 'README.md', revision:verified } });
      case 'file': return route.fulfill({ json: { path:dir, content:'Exact public body', is_binary:false, revision:verified } });
      case 'languages': return route.fulfill({ json: {revision:verified,bytes:10,groups:[{name:'Go',bytes:10}]} });
      case 'last-changes': return route.fulfill({ json: { revision:verified,changes:[],complete:true } });
      case 'raw': return route.fulfill({ contentType:'text/plain',body:'Exact public body' });
      default: return route.fallback();
    }
  });
  return { reads, receivedWatch, visiblePush, catalogReread, warm: () => { warm = true; }, advance: () => { revision = after; }, deny: () => { denied = true; } };
}

test('anonymous public Code waits for fresh content and keeps shared file/raw pins on open', async ({ page }) => {
  const fixture = await publicCodeFixture(page, false, true);
  await page.goto(originPath);
  await expect(page.getByRole('heading', { name: 'Public Code unavailable' })).toBeVisible();
  await expect(page.getByText('Public repository content is being prepared. Try again shortly.')).toBeVisible();
  await expect(page.getByText('This managed Lore directory contains no files.')).toHaveCount(0);
  expect(fixture.reads).toEqual([{ resource: 'branch-catalog', branch: 'default', revision: null }]);
  fixture.warm();
  await page.getByRole('button', { name: 'Retry', exact: true }).click();
  await expect(page.getByText('Root public README', { exact: true })).toBeVisible();
  await expect(page.getByText('Initial public state', { exact: true })).toBeVisible();
  expect(fixture.reads.filter(({resource}) => resource === 'history' || resource === 'tree' || resource === 'readme')
    .every(({branch,revision}) => branch === 'default' && revision === before)).toBe(true);
  await page.getByRole('button', { name: 'src', exact: true }).click();
  await expect(page.getByText('Folder public README', { exact: true })).toBeVisible();
  const fileStart = fixture.reads.length;
  await page.getByRole('button', { name: 'before.txt', exact: true }).click();
  await expect(page.getByText('Exact public body', { exact: true })).toBeVisible();
  await expect(page).toHaveURL(new RegExp('revision=' + before));
  expect(fixture.reads.slice(fileStart).filter(({resource}) => resource === 'file'))
    .toEqual([{ resource:'file',branch:'default',revision:before }]);
  const raw = await page.getByRole('link',{name:'Raw',exact:true}).getAttribute('href');
  expect(raw).toContain('code_branch=default');
  expect(raw).toContain('revision=' + before);
  const historicalStart = fixture.reads.length;
  await page.reload();
  await expect(page.getByText('Exact public body', { exact: true })).toBeVisible();
  expect(fixture.reads.slice(historicalStart).filter(({resource}) => resource === 'file'))
    .toEqual([{ resource:'file',branch:null,revision:before }]);
  await expect(page.getByRole('link',{name:'Raw',exact:true})).not.toHaveAttribute('href',/code_branch/);
});

test('signed-in public Code follows shared branch catalog, not the personalized push tip', async ({ page }) => {
  const fixture = await publicCodeFixture(page, true);
  await page.goto(originPath + '?branch=' + feature + '&path=src');
  await expect(page.getByRole('button',{name:'before.txt',exact:true})).toBeVisible();
  await fixture.receivedWatch.promise;
  fixture.visiblePush.resolve();
  await fixture.catalogReread.promise;
  await expect(page.getByRole('button',{name:'before.txt',exact:true})).toBeVisible();
  fixture.advance();
  await expect(page.getByRole('button',{name:'after.txt',exact:true})).toBeVisible();
  await expect(page.getByText('Latest public state',{exact:true})).toBeVisible();
  expect(fixture.reads.some(({revision}) => revision === nonPublic)).toBe(false);
  expect(fixture.reads.filter(({resource}) => resource === 'tree' || resource === 'branch-catalog')
    .every(({branch}) => branch === feature)).toBe(true);
  const history = page.getByRole('link',{name:'History',exact:true});
  await expect(history).toHaveAttribute('href', originPath + '/commits?branch=' + feature);
  await history.click();
  await expect(page.getByRole('heading',{name:'Commits',exact:true})).toBeVisible();
  await expect(page.getByRole('link',{name:'Latest public state',exact:true})).toBeVisible();
  expect(fixture.reads.at(-1)).toMatchObject({resource:'history',branch:feature,revision:null});
});

test('a positively verified unborn public branch displays empty Code without borrowing another branch', async ({ page }) => {
  const fixture = await publicCodeFixture(page, false, false, true);
  await page.goto(originPath + '?branch=' + feature);
  await expect(page.getByText('This managed Lore directory contains no files.')).toBeVisible();
  await expect(page.getByText('This branch is unavailable.')).toHaveCount(0);
  expect(fixture.reads.filter(({resource}) => resource === 'tree'))
    .toEqual([{ resource: 'tree', branch: feature, revision: null }]);
  expect(fixture.reads.every(({branch, revision}) => branch === feature && revision === null)).toBe(true);
});

test('live public previews keep the existing one-click 3D action without an automatic native read', async ({ page }) => {
  await publicCodeFixture(page, false);
  await page.route('**/api/v1/preview-plugins', (route) => route.fulfill({ json: previewCatalog(['glb']) }));
  await page.route('**' + apiPath + '/tree?*', (route) => {
    const query = new URL(route.request().url()).searchParams;
    expect(query.get('code_branch')).toBe('default');
    expect(query.get('revision')).toBe(before);
    return route.fulfill({ json: { entries: [{ path: 'model.glb', kind: 'file' }], revision: before, verified_revision: before } });
  });
  await page.route('**' + apiPath + '/file?*', (route) => {
    const query = new URL(route.request().url()).searchParams;
    expect(query.get('code_branch')).toBe('default');
    expect(query.get('revision')).toBe(before);
    expect(query.get('view')).toBe('asset-metadata');
    return route.fulfill({ json: { view: 'asset-metadata', preview_plugin: 'glb', path: 'model.glb', size: 64, revision: before } });
  });
  const previewRequests: URLSearchParams[] = [];
  await page.route('**' + apiPath + '/glb-preview?*', (route) => {
    previewRequests.push(new URL(route.request().url()).searchParams);
    return route.fulfill({ status: 404 });
  });
  await page.goto(originPath);
  await page.getByRole('button', { name: 'model.glb', exact: true }).click();
  const preview = page.getByRole('button', { name: 'Open 3D preview', exact: true });
  await expect(preview).toBeVisible();
  await expect(page.getByRole('link', { name: 'Download original', exact: true })).toHaveAttribute('href', /download=1&code_branch=default/);
  expect(previewRequests).toHaveLength(0);
  await preview.click();
  await expect(page.getByText('This pinned geometry is unavailable.')).toBeVisible();
  expect(previewRequests.map(query => Object.fromEntries(query))).toEqual([{ path: 'model.glb', revision: before }]);
});

test('an access denial clears an already-open public Code view rather than retaining or falling back', async ({ page }) => {
  const fixture = await publicCodeFixture(page, true);
  await page.goto(originPath);
  await expect(page.getByText('Root public README', { exact: true })).toBeVisible();
  await expect(page.getByText('Initial public state', { exact: true })).toBeVisible();
  await fixture.receivedWatch.promise;
  const shown = fixture.reads.length;
  fixture.deny();
  fixture.visiblePush.resolve();
  await expect(page.getByRole('heading', { name: 'Public Code unavailable' })).toBeVisible();
  await expect(page.getByText('Root public README', { exact: true })).toHaveCount(0);
  await expect(page.getByText('Initial public state', { exact: true })).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'before.txt', exact: true })).toHaveCount(0);
  expect(fixture.reads.slice(shown)).toEqual([{ resource:'branch-catalog', branch:'default', revision:null }]);
});
