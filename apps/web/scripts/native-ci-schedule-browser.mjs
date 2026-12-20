import assert from 'node:assert/strict';
import { chromium, expect } from '@playwright/test';

const [origin, repositoryId] = process.argv.slice(2);
const executablePath = process.env.SOURCELAB_TEST_CHROMIUM;
const browser = await chromium.launch({ args: ['--no-sandbox'], ...(executablePath ? { executablePath } : {}) });
try {
  for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark']]) {
    const page = await browser.newPage({ viewport: { width, height: 850 }, colorScheme });
    const login = await page.request.post(`${origin}/api/v1/auth/login`, {
      headers: { Origin: origin },
      data: { email: 'mirrorowner@example.test', password: 'disposable-strong-password' },
    });
    assert.equal(login.status(), 200);
    const csrf = (await page.context().cookies()).find((cookie) => cookie.name === 'sourcelab_csrf');
    assert.ok(csrf);
    const settings = `${origin}/api/v1/admin/configuration`;
    const setInstanceClaims = async (enabled) => {
      const current = await page.request.get(settings);
      assert.equal(current.status(), 200);
      const saved = await page.request.patch(settings, {
        headers: { Origin: origin, 'X-CSRF-Token': csrf.value },
        data: { revision: (await current.json()).revision, changes: { 'ci.runner_claims_enabled': enabled } },
      });
      assert.equal(saved.status(), 200, await saved.text());
    };
    const api = `${origin}/api/v1/repos/${repositoryId}/ci-pipeline-schedule`;
    await page.goto(`${origin}/mirrorowner/scheduled-pipeline/pipelines`);
    await expect(page.getByRole('heading', { name: 'Pipelines', level: 1 })).toBeVisible();
    const manage = page.getByRole('button', { name: 'Manage pipeline schedule' });
    await manage.click();
    const panel = page.getByRole('region', { name: 'Pipeline schedule' });
    const nextRun = panel.getByText(/Next run:/);
    const lastResult = panel.getByText('Last attempt: Previous scheduled run is still pending');
    const interval = panel.getByLabel('Interval in minutes');
    const pause = panel.getByRole('button', { name: 'Pause schedule', exact: true });
    const resume = panel.getByRole('button', { name: 'Resume schedule', exact: true });
    await expect(nextRun).toBeVisible();
    await expect(lastResult).toBeVisible();
    await expect(interval).toHaveValue('30');
    await interval.fill('45');
    await pause.press('Enter');
    await expect(panel.getByRole('status')).toHaveText('Pipeline schedule paused. Existing runs are unchanged.');
    await expect(resume).toBeFocused();
    await expect(nextRun).toHaveCount(0);
    await expect(lastResult).toBeVisible();
    await expect(interval).toHaveValue('45');
    const paused = await page.request.get(api);
    assert.equal(paused.status(), 200);
    assert.equal((await paused.json()).interval_minutes, 30);
    await page.reload();
    await manage.click();
    await expect(resume).toBeVisible();
    await expect(interval).toHaveValue('30');
    await expect(nextRun).toHaveCount(0);
    await resume.click();
    await expect(panel.getByRole('status')).toHaveText('Pipeline schedule resumed.');
    await expect(nextRun).toBeVisible();
    await expect(lastResult).toBeVisible();
    const localPause = panel.getByText('Schedule paused for this repository.', { exact: true });
    const instancePause = panel.getByText('Instance policy pauses new scheduled runs. Existing runs are unchanged.', { exact: true });
    const refresh = panel.getByRole('button', { name: 'Refresh schedule' });
    await setInstanceClaims(false);
    await refresh.click();
    await expect(instancePause).toBeVisible();
    await expect(localPause).toHaveCount(0);
    await expect(nextRun).toHaveCount(0);
    await pause.click();
    await expect(localPause).toBeVisible();
    await expect(instancePause).toBeVisible();
    await expect(nextRun).toHaveCount(0);
    await resume.click();
    await expect(panel.getByRole('status')).toHaveText('Repository schedule resumed. Instance policy still pauses new scheduled runs.');
    await expect(localPause).toHaveCount(0);
    await expect(instancePause).toBeVisible();
    await expect(nextRun).toHaveCount(0);
    await panel.getByRole('button', { name: 'Save schedule' }).click();
    await expect(panel.getByRole('status')).toHaveText('Pipeline schedule saved.');
    await expect(instancePause).toBeVisible();
    await expect(nextRun).toHaveCount(0);
    await setInstanceClaims(true);
    await refresh.click();
    await expect(nextRun).toBeVisible();
    await expect(instancePause).toHaveCount(0);
    await expect(lastResult).toBeVisible();
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), width);
    console.log(`${width}px ${colorScheme}: local, instance and combined pause, no promised run while paused, retained last attempt and draft, keyboard focus.`);
    await page.close();
  }
} finally {
  await browser.close();
}
