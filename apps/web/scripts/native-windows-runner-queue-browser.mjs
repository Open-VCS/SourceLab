import assert from 'node:assert/strict';
import { verifyHostedOutputs } from './windows-hosted-output-browser.mjs';
import { join } from 'node:path';
import { chromium, expect } from '@playwright/test';

const [origin, repo, slug, initial, width, artifactFile] = process.argv.slice(2);
const executablePath = process.env.SOURCELAB_TEST_CHROMIUM;
const browser = await chromium.launch(executablePath ? { executablePath } : {});
try {
  const page = await browser.newPage({ viewport: { width: Number(width), height: 850 }, colorScheme: width === '390' ? 'dark' : 'light' });
  await page.goto(`${origin}/sign-in`);
  await page.getByLabel('Email').fill('mirrorowner@example.test');
  await page.getByLabel('Password').fill('disposable-strong-password');
  await Promise.all([
    page.waitForResponse(res => res.url() === `${origin}/api/v1/auth/login` && res.ok()),
    page.getByRole('button', { name: 'Sign in', exact: true }).click(),
  ]);
  await page.goto(`${origin}/mirrorowner/${slug}/settings/revision-status`);
  const panel = page.getByRole('region', { name: 'SourceLab runners' });
  await panel.getByLabel('Include pull requests targeting this branch').check();
  await panel.getByLabel('Runner mode').selectOption({label: 'Manual Windows pipeline'});
  await expect(panel.getByLabel('Include pull requests targeting this branch')).toHaveCount(0);
  const optIn = panel.getByRole('checkbox', {name:'Host build logs and artifacts'});
  await expect(optIn).not.toBeChecked();
  await optIn.check();
  await expect(panel.getByText(/4 MiB total/)).toBeVisible();
  await panel.getByLabel('Runner mode').selectOption({label:'Automatic branch jobs'});
  await expect(optIn).toHaveCount(0);
  await panel.getByLabel('Runner mode').selectOption({label:'Manual Windows pipeline'});
  await expect(optIn).not.toBeChecked();
  await optIn.check();
  const branch = await panel.getByRole('combobox', {name: /^Branch/}).inputValue();
  await panel.getByLabel('Runner check context').fill('windows/build');
  const api = `${origin}/api/v1/repos/${repo}`;
  const [registration] = await Promise.all([
    page.waitForResponse(res => res.url() === api + '/ci-runners' && res.request().method() === 'POST'),
    panel.getByRole('button', {name: 'Register runner'}).click(),
  ]);
  assert.equal(registration.status(), 201);
  const {id: runner, pull_requests, pipeline_protocol, pipeline_output,token} = await registration.json();
  assert.equal(pull_requests, false);
  assert.equal(pipeline_protocol, 'windows-dedicated-v1');
  assert.equal(pipeline_output, 'windows-attachments-v1');
  await panel.getByRole('button', {name: 'Hide runner token'}).click();
  await panel.getByRole('button', {name: 'View jobs'}).click();
  const queue = panel.getByRole('region', {name: 'Manual Windows pipeline'});
  const submit = queue.getByRole('button', {name: 'Queue this revision'});
  const refresh = queue.getByRole('button', {name: 'Refresh branch'});
  await expect(panel.getByText('No jobs for this registration.')).toBeVisible();
  await expect(queue.getByText(initial, {exact:true})).toBeVisible();
  await expect(queue.getByText('Protect this branch before queuing a Windows pipeline.')).toBeVisible();
  await expect(submit).toBeDisabled();

  // Admin changes the real protection while the UI remains open.
  const csrf = (await page.context().cookies()).find(c => c.name === 'sourcelab_csrf')?.value;
  assert.ok(csrf);
  const catalog = async () => {
    const response = await page.request.get(api + '/branch-catalog');
    assert.equal(response.status(), 200);
    const found = (await response.json()).branches.find(x => x.id === branch);
    assert.ok(found);
    return found.revision;
  };
  const protect = async (value) => {
    const response = await page.request.put(api + '/branches/' + branch + '/protection', {
      headers: {'Origin': origin, 'X-CSRF-Token': csrf},
      data: {revision: await catalog(), expected_protected: !value, protected: value, confirm_unprotect: !value},
    });
    assert.equal(response.status(), 200, await response.text());
  };
  await protect(true);
  await refresh.click();
  await expect(submit).toBeEnabled();
  const jobsURL = api + '/ci-runners/' + runner + '/jobs';
  const enqueue = () => Promise.all([page.waitForResponse(res => res.url() === jobsURL && res.request().method() === 'POST'), submit.click()]);
  // No silent repin or auto-retry on a client/server race.
  await protect(false);
  const [stale] = await enqueue();
  assert.equal(stale.status(), 409);
  await expect(queue.getByRole('alert')).toContainText('Refresh the branch');
  await expect(submit).toBeDisabled();
  assert.deepEqual(await (await page.request.get(jobsURL)).json(), []);

  await protect(true);
  await refresh.click();
  const revision = await catalog();
  await expect(queue.getByText(revision, {exact:true})).toBeVisible();
  if (process.env.SOURCELAB_TEST_WINDOWS_QUEUE_SCREENSHOTS) {
    await panel.screenshot({path: join(process.env.SOURCELAB_TEST_WINDOWS_QUEUE_SCREENSHOTS, width + '-runner-queue.png')});
  }
  const [created] = await enqueue();
  assert.equal(created.status(), 201, await created.text());
  assert.deepEqual(created.request().postDataJSON(), {branch_id: branch, revision});
  await expect(queue.getByRole('status')).toHaveText('Revision submitted. See its current status in the job list below.');
  const jobs = panel.getByRole('list', {name: 'Recent runner jobs'});
  await expect(jobs.getByText(revision.slice(0,12), {exact:true})).toBeVisible();
  await refresh.click();
  const [duplicate] = await enqueue();
  assert.equal(duplicate.status(), 200);
  assert.equal((await duplicate.json()).id, (await created.json()).id);
  await expect(jobs.getByRole('listitem')).toHaveCount(1);
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), Number(width));
  await verifyHostedOutputs({browser,page,panel,origin,jobsURL,revision,token,artifactFile});
  await panel.getByLabel('Runner mode').selectOption({label:'Manual Windows pipeline'});
  await expect(optIn).not.toBeChecked();
  await panel.getByLabel('Runner check context').fill('windows/local');
  const [local] = await Promise.all([
    page.waitForResponse(res => res.url() === api + '/ci-runners' && res.request().method() === 'POST'),
    panel.getByRole('button', {name: 'Register runner'}).click(),
  ]);
  assert.equal(local.status(),201);
  assert.ok(!(await local.json()).pipeline_output);
  console.log(width + 'px: protected revision queue, local-only default, signed-in log and checksum-verified artifact download, failure log only, revoked retry and guest/read-only denial.');
} finally {
  await browser.close();
}
