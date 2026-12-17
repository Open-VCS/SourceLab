import assert from 'node:assert/strict';
import { createInterface } from 'node:readline/promises';
import { chromium, expect as baseExpect } from '@playwright/test';

const [origin, rawWidth, repo] = process.argv.slice(2);
const expect = baseExpect.configure({ timeout: 12_000 });
const inbox = createInterface({ input: process.stdin });
const mailedCode = new Promise((resolve) => { inbox.once('line', resolve); });
const browser = await chromium.launch({
  args: ['--no-sandbox'],
  ...(process.env.SOURCELAB_TEST_CHROMIUM ? { executablePath: process.env.SOURCELAB_TEST_CHROMIUM } : {}),
});
const base = `/api/v1/repos/${repo}`;
const device = { viewport: { width: Number(rawWidth), height: 850 }, colorScheme: rawWidth === '390' ? 'dark' : 'light' };

async function signIn(page, name) {
  const response = await page.request.post(`${origin}/api/v1/auth/login`, {
    headers: { Origin: origin },
    data: { email: `${name}@example.test`, password: 'disposable-watched-issue-password' },
  });
  assert.equal(response.status(), 200);
  const csrf = (await page.context().cookies()).find(({ name }) => name === 'sourcelab_csrf');
  assert.ok(csrf);
  return { Origin: origin, 'X-CSRF-Token': csrf.value };
}

try {
  const author = await browser.newPage(device);
  const reader = await browser.newPage(device);
  const ownerHeaders = await signIn(author, 'mailowner');
  const readerHeaders = await signIn(reader, 'mailreader');
  const watch = await reader.request.put(`${origin}${base}/watch`, { headers: readerHeaders });
  assert.equal(watch.status(), 200);

  await reader.goto(`${origin}/@me/preferences`);
  const email = reader.getByRole('region', { name: 'Email notifications', exact: true });
  const inApp = reader.getByRole('region', { name: 'Notifications', exact: true });
  const option = email.getByRole('checkbox', { name: 'New issues on watched repositories' });
  await expect(option).not.toBeChecked();
  await expect(option).toBeDisabled();
  const issueOpts = inApp.getByRole('checkbox', { name: 'Issues', exact: true });
  await expect(issueOpts).toBeChecked();
  const before = await author.request.post(`${origin}${base}/issues`, { headers: ownerHeaders, data: {title:'Before opt-in',body:''} });
  assert.equal(before.status(),201,await before.text());

  const verification = reader.getByRole('region', { name: 'Email verification', exact: true });
  await verification.getByRole('button',{name:'Send verification code',exact:true}).click();
  await expect(verification.getByText('The relay accepted your code.',{exact:false})).toBeVisible();
  const code = await mailedCode;
  if (!code || code.length !== 43) throw new Error('Disposable verification proof unavailable.');
  await verification.getByLabel('Verification code',{exact:true}).evaluate((input,value)=>{
    input.value=value;
    input.dispatchEvent(new Event('input',{bubbles:true}));
  },code);
  await verification.getByRole('button',{name:'Verify email',exact:true}).click();
  await expect(verification.getByText('Your current email is verified.',{exact:true})).toBeVisible();
  await expect(option).toBeEnabled();
  await option.press('Space');
  await expect(email.getByRole('status')).toHaveText('New issue emails are on.');
  await expect(issueOpts).toBeChecked();

  const opened = await author.request.post(`${origin}${base}/issues`, { headers: ownerHeaders, data:{title:'Confidential title',body:'Not for email.'} });
  assert.equal(opened.status(),201,await opened.text());
  await expect.poll(async ()=>{
    const response=await author.request.get(`${origin}/api/v1/admin/background-jobs?queue=issue_email`);
    return (await response.json()).email_summary?.counts?.accepted_by_relay ?? 0;
  }).toBe(1);

  await option.press('Space');
  await expect(email.getByRole('status')).toHaveText('New issue emails are off.');
  await expect(issueOpts).toBeChecked();
  assert.equal(await reader.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
  console.log(`Verified opt-in, isolated issue email and unchanged inbox at ${rawWidth}px.`);
} finally {
  inbox.close();
  await browser.close();
}
