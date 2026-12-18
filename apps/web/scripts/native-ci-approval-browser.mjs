import assert from 'node:assert/strict';
import { chromium, expect } from '@playwright/test';

const [origin, repositoryId, branch, revision, plan] = process.argv.slice(2);
const executablePath = process.env.SOURCELAB_TEST_CHROMIUM;
const browser = await chromium.launch(executablePath ? { executablePath } : {});
const url = `${origin}/mirrorowner/approval-pipeline/pipelines`;
const endpoint = `/api/v1/repos/${repositoryId}/ci-pipelines`;
const session = async (width, colorScheme, email, password) => {
  const page = await browser.newPage({ viewport: { width, height: 850 }, colorScheme });
  await page.goto(`${origin}/sign-in`);
  await page.getByLabel('Email').fill(email);
  await page.getByLabel('Password').fill(password);
  const response = page.waitForResponse((res) => res.url() === `${origin}/api/v1/auth/login`);
  await page.getByRole('button', { name: 'Sign in', exact: true }).click();
  assert.equal((await response).status(), 200);
  await page.goto(url);
  return page;
};
const activeRow = (page) => page.getByRole('list', { name: 'Recent pipelines' }).getByRole('listitem')
  .filter({ has: page.getByRole('button', { name: 'Cancel pipeline', exact: true }) });
try {
  for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark']]) {
    const owner = await session(width, colorScheme, 'mirrorowner@example.test', 'disposable-strong-password');
    await owner.goto(`${origin}/mirrorowner/approval-pipeline/settings/deployment-targets`);
    await expect(owner.getByRole('heading', { name: 'Deployment targets', exact: true })).toBeVisible();
    const freeze = owner.getByRole('button', { name: 'Freeze Staging', exact: true });
    await expect(freeze).toBeVisible();
    await freeze.click();
    await expect(owner.getByText('Staging frozen. New approvals, claims and checkout are blocked.', { exact: true })).toBeVisible();
    await owner.getByRole('button', { name: 'Unfreeze Staging', exact: true }).click();
    await expect(owner.getByText('Staging unfrozen. The job needs a fresh independent approval.', { exact: true })).toBeVisible();
    await owner.goto(url);
    await owner.getByRole('button', { name: 'Preview pipeline plan' }).click();
    await expect(owner.getByText('Requires deployment approval', { exact: false })).toBeVisible();
    const submit = owner.getByRole('button', { name: 'Run pipeline', exact: true });
    await expect(submit).toBeDisabled();
    await owner.getByRole('checkbox', { name: 'Run jobs in parallel' }).check();
    const created = owner.waitForResponse((res) => res.url().endsWith(endpoint) && res.request().method() === 'POST');
    await submit.click();
    const queued = await created;
    assert.equal(queued.status(), 201);
    assert.deepEqual(queued.request().postDataJSON(), {
      branch_id: branch, revision, executor: 'docker', parallel: true, approval_plan_sha256: plan,
    });
    const run = await queued.json();
    await activeRow(owner).getByRole('button', { name: 'View jobs' }).click();
    await expect(owner.getByText('Another repository administrator must approve this job.')).toBeVisible();
    await expect(owner.getByText('Deployment target: Staging', { exact: true })).toBeVisible();
    await expect(owner.getByRole('button', { name: 'Approve Deploy' })).toHaveCount(0);

    const reviewer = await session(width, colorScheme, 'approver@example.test', 'disposable-approver-password');
    await activeRow(reviewer).getByRole('button', { name: 'View jobs' }).click();
    const approved = reviewer.waitForResponse((res) => res.url().endsWith(`${endpoint}/${run.id}/jobs/Deploy/approval`) && res.request().method() === 'PUT');
    await reviewer.getByRole('button', { name: 'Approve Deploy' }).click();
    assert.equal((await approved).status(), 201);
    await expect(reviewer.getByText('Approved until', { exact: false })).toBeVisible();
    await reviewer.getByRole('button', { name: 'Revoke approval for Deploy' }).click();
    await expect(reviewer.getByText('Deploy · Awaiting approval')).toBeVisible();
    assert.equal(await reviewer.evaluate(() => document.documentElement.scrollWidth), width);
    await reviewer.close();
    await activeRow(owner).getByRole('button', { name: 'Cancel pipeline', exact: true }).click();
    await owner.getByRole('button', { name: 'Confirm cancellation', exact: true }).click();
    await expect(activeRow(owner)).toHaveCount(0);
    await owner.close();
    console.log(`${width}px ${colorScheme}: previewed and queued the exact native revision, blocked self-approval, approved and revoked through a second admin.`);
  }
} finally {
  await browser.close();
}
