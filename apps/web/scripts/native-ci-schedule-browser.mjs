import assert from 'node:assert/strict';
import { chromium, expect } from '@playwright/test';

const [origin, repositoryId] = process.argv.slice(2);
const executablePath = process.env.SOURCELAB_TEST_CHROMIUM;
const browser = await chromium.launch({ args: ['--no-sandbox'], ...(executablePath ? { executablePath } : {}) });
try {
  for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark']]) {
    const page = await browser.newPage({ viewport: { width, height: 850 }, colorScheme });
    const login = await page.request.post(origin + '/api/v1/auth/login', {
      headers: { Origin: origin },
      data: { email: 'mirrorowner@example.test', password: 'disposable-strong-password' },
    });
    assert.equal(login.status(), 200);
    const api = `${origin}/api/v1/repos/${repositoryId}/ci-pipeline-schedule`;
    await page.goto(origin + '/mirrorowner/scheduled-pipeline/pipelines');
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
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), width);
    console.log(`${width}px ${colorScheme}: persisted pause, keyboard focus, last run and draft preserved, resume only changes future schedule.`);
    await page.close();
  }
} finally {
  await browser.close();
}
