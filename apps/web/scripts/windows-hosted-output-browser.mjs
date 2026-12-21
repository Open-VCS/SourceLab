import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { join } from 'node:path';
import { readFile } from 'node:fs/promises';
import { expect } from '@playwright/test';

const sha = bytes => createHash('sha256').update(bytes).digest('hex');

// Use the real bearer-authenticated worker routes. The installed Windows ZIP
// is separately qualified against these same endpoints in its native gate.
export async function verifyHostedOutputs({ browser, page, panel, origin, jobsURL, revision, token, artifactFile }) {
  const base = origin + '/api/v1/ci/runner-job';
  const auth = { Authorization: 'Bearer ' + token, 'X-SourceLab-Windows-Pipeline': '1', 'X-SourceLab-Windows-Output': 'windows-attachments-v1' };
  async function worker(data, expected) {
    const res = await fetch(base, { method: 'POST', headers: {...auth, 'Content-Type':'application/json'}, body: JSON.stringify(data) });
    assert.equal(res.status,expected,'worker ' + data.action);
    return expected === 200 ? res.json() : null;
  }
  const archive = await readFile(artifactFile);
  const log = 'completed at ' + revision + '\n';
  async function complete(result) {
    const job = await worker({action:'claim'},200);
    assert.equal(job.revision, revision);
    assert.equal(job.output_capability,'windows-attachments-v1');
    for (const [kind, data] of [['log',log],['artifact',archive]]) {
      const res = await fetch(base + '/' + job.id + '/output/' + kind, {method:'PUT',headers:{...auth,
        'X-SourceLab-CI-Lease':job.lease,'X-SourceLab-CI-Revision':revision,'X-SourceLab-CI-Pipeline-Digest':job.pipeline_digest},body:data});
      assert.equal(res.status,204,'upload ' + kind);
    }
    await panel.getByRole('button',{name:'Refresh jobs'}).click();
    await expect(panel.getByText('Outputs appear after the job finishes.')).toBeVisible();
    await expect(panel.getByRole('link',{name:'Download artifacts'})).toHaveCount(0);
    await worker({action:'finish',id:job.id,lease:job.lease,result},204);
    await panel.getByRole('button',{name:'Refresh jobs'}).click();
    await expect(panel.getByRole('link',{name:'View build log'})).toBeVisible();
    return job;
  }
  const ok = await complete('success');
  const link = panel.getByRole('link',{name:'Download artifacts'});
  const checksum = panel.getByRole('button',{name:'Show checksum'});
  await checksum.click();
  await expect(panel.getByText(sha(archive),{exact:true})).toBeVisible();
  await expect(panel.getByText(archive.length.toLocaleString()+' bytes',{exact:true})).toBeVisible();
  if (process.env.SOURCELAB_TEST_WINDOWS_QUEUE_SCREENSHOTS) {
    await panel.screenshot({path:join(process.env.SOURCELAB_TEST_WINDOWS_QUEUE_SCREENSHOTS,page.viewportSize().width+'-hosted-outputs.png')});
  }
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth),page.viewportSize().width);
  const path = jobsURL + '/' + ok.id + '/output/artifact';
  const [download] = await Promise.all([page.waitForEvent('download'),link.click()]);
  assert.equal(await download.failure(),null);
  assert.equal(download.suggestedFilename(),'sourcelab-job-artifacts.tar');
  const downloaded = await readFile(await download.path());
  assert.deepEqual(downloaded,archive);
  const receipt = await page.request.get(path);
  assert.equal(receipt.status(),200);
  assert.equal(receipt.headers()['x-sourcelab-ci-content-sha256'],sha(downloaded));
  assert.equal(receipt.headers()['x-sourcelab-ci-revision'],revision);
  assert.equal(receipt.headers()['x-sourcelab-ci-pipeline-digest'],ok.pipeline_digest);
  const readLog = async () => {
    const [tab] = await Promise.all([page.waitForEvent('popup'),panel.getByRole('link',{name:'View build log'}).click()]);
    await expect(tab.locator('body')).toContainText(log.trim());
    await tab.close();
  };
  await readLog();
  // Fresh, separate browser session cannot use a copied admin link; signing in
  // as a read-only repository collaborator cannot turn it into an authorization grant.
  const visitor = await browser.newPage();
  try {
    const guest = await visitor.request.get(path);
    assert.ok([401,403,404].includes(guest.status()));
    await visitor.goto(origin + '/sign-in');
    await visitor.getByLabel('Email').fill('outputviewer@example.test');
    await visitor.getByLabel('Password').fill('disposable-viewer-password');
    const [login] = await Promise.all([visitor.waitForResponse(r=>r.url()===origin+'/api/v1/auth/login'),visitor.getByRole('button',{name:'Sign in',exact:true}).click()]);
    assert.equal(login.status(),200);
    const other = await visitor.request.get(path);
    assert.equal(other.status(),403);
    await visitor.goto(page.url());
    await expect(visitor.getByRole('link',{name:'Download artifacts'})).toHaveCount(0);
  } finally { await visitor.close(); }
  await panel.getByRole('button',{name:'Retry job'}).click();
  await panel.getByRole('button',{name:'Confirm retry'}).click();
  await expect(panel.getByText('Outputs appear after the job finishes.')).toBeVisible();
  const failed = await complete('failure');
  assert.notEqual(failed.id,ok.id);
  await expect(panel.getByText('Failed jobs do not publish artifacts.')).toBeVisible();
  await expect(link).toHaveCount(0);
  await expect(checksum).toHaveCount(0);
  assert.equal((await page.request.get(jobsURL+'/'+failed.id+'/output/artifact')).status(),404);
  assert.equal((await page.request.get(path)).status(),404);
  await readLog();
}
