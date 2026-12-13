import assert from 'node:assert/strict';
import { chromium, expect as baseExpect } from '@playwright/test';
import { themeToken } from '../tests/playwright/theme-token.ts';

const [origin, rawWidth, colorScheme] = process.argv.slice(2);
const expect = baseExpect.configure({ timeout: 12_000 });
const browser = await chromium.launch({
  args: ['--no-sandbox'],
  ...(process.env.SOURCELAB_TEST_CHROMIUM ? { executablePath: process.env.SOURCELAB_TEST_CHROMIUM } : {}),
});
const device = { viewport: { width: Number(rawWidth), height: 850 }, colorScheme };
const password = 'disposable-account-invitation-password';
const invitePath = '/api/v1/admin/registration-invitations';
const registerPath = '/api/v1/auth/register';
const settingsPath = '/api/v1/admin/configuration';

async function register(page, username) {
  const reply = await page.request.post(origin + registerPath, {
    headers: { Origin: origin },
    data: { username, email: `${username}@example.test`, password },
  });
  assert.equal(reply.status(), 201, await reply.text());
  return (await reply.json()).user;
}


// Both routes must use the same card, field and primary action, not merely
// equivalent class names. Query computed styles in the production frontend.
async function authAppearance(page, heading, action) {
  const region = page.getByRole('region', { name: heading, exact: true });
  await expect(region.getByRole('button', { name: action, exact: true })).toBeVisible();
  return region.evaluate((element) => {
    const card = getComputedStyle(element.querySelector('.auth-card'));
    const email = getComputedStyle(element.querySelector('input[name="email"]'));
    const submit = getComputedStyle(element.querySelector('button[type="submit"]'));
    return {
      card: [card.maxWidth, card.padding, card.backgroundColor, card.borderColor, card.borderRadius],
      email: [email.minHeight, email.padding, email.color, email.backgroundColor, email.borderColor],
      submit: [submit.minHeight, submit.padding, submit.color, submit.backgroundColor, submit.borderRadius],
    };
  });
}

try {
  const admin = await browser.newPage(device);
  const member = await browser.newPage(device);
  const invitee = await browser.newPage(device);
  assert.equal((await register(admin, 'operator')).is_admin, true);
  assert.equal((await register(member, 'member')).is_admin, false);
  const csrf = (await admin.context().cookies()).find((cookie) => cookie.name === 'sourcelab_csrf');
  assert.ok(csrf);
  const configuration = await admin.request.get(origin + settingsPath);
  const revision = (await configuration.json()).revision;
  const activation = await admin.request.patch(origin + settingsPath, {
    headers: { Origin: origin, 'X-CSRF-Token': csrf.value },
    data: { revision, changes: {
      'authentication.allow_public_registration': false,
      'authentication.allow_invitation_registration': true,
    } },
  });
  assert.equal(activation.status(), 200, await activation.text());
  await member.goto(`${origin}/admin/invitations`);
  await expect(member.getByRole('alert')).toContainText('Only instance administrators');
  assert.equal((await member.request.get(origin + invitePath)).status(), 403);
  await admin.goto(`${origin}/admin/settings?section=authentication`);
  const welcome = admin.getByLabel('Registration welcome message', { exact: true });
  await welcome.fill('## Join the studio\n\n[Read the handbook](https://example.test/handbook)\n\n[Not a link](javascript:alert%281%29)\n\n<script>window.untrustedWelcome=true</script>');
  await admin.getByText('Preview welcome message', { exact: true }).click();
  await expect(admin.getByRole('heading', { name: 'Join the studio' })).toBeVisible();
  await admin.getByRole('button', { name: 'Save changes', exact: true }).click();
  await expect(admin.getByRole('button', { name: 'Save changes', exact: true })).toBeDisabled();
  await admin.reload();
  await expect(welcome).toHaveValue(/Join the studio/);
  await admin.goto(`${origin}/admin/users`);
  await admin.getByRole('link', { name: 'Registration invitations', exact: true }).click();
  await expect(admin.getByRole('heading', { name: 'Registration invitations' })).toBeVisible();
  await admin.getByLabel('Invitee’s email').fill('joining@example.test');
  await admin.getByRole('button', { name: 'Create invitation' }).click();
  await expect(admin.getByRole('heading', { name: 'Invitation created' })).toBeVisible();
  const code = await admin.getByLabel('Invitation code').inputValue();
  assert.match(code, /^[A-Za-z0-9_-]{43}$/);
  await admin.getByRole('button', { name: 'I’ve saved the code' }).click();
  await expect(admin.getByLabel('Invitation code')).toHaveCount(0);
  const listing = await admin.request.get(origin + invitePath);
  const metadata = await listing.text();
  assert.equal(listing.status(), 200);
  assert.ok(!metadata.includes(code) && !metadata.includes('digest'));
  assert.equal(await admin.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
  await invitee.goto(`${origin}/sign-in`);
  const signInAppearance = await authAppearance(invitee, 'Sign in to SourceLab', 'Sign in');
  assert.equal(signInAppearance.card[0], '440px');
  assert.equal(signInAppearance.email[0], '46px');
  assert.equal(signInAppearance.submit[3], await themeToken(invitee, 'background-color', '--color-signal-1'));
  assert.ok(await invitee.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
  await invitee.getByRole('link', { name: 'Create one', exact: true }).click();
  assert.deepEqual(await authAppearance(invitee, 'Create your account', 'Create account'), signInAppearance);
  await expect(invitee.getByRole('heading', { name: 'Join the studio' })).toBeVisible();
  await expect(invitee.getByRole('link', { name: 'Read the handbook' })).toHaveAttribute('href', 'https://example.test/handbook');
  await expect(invitee.getByRole('link', { name: 'Not a link' })).toHaveCount(0);
  assert.equal(await invitee.evaluate(() => window.untrustedWelcome), undefined);
  assert.equal(await invitee.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
  await expect(invitee.getByLabel('Invitation code')).toBeVisible();
  await invitee.getByLabel('Username', { exact: true }).fill('joining');
  await invitee.getByLabel('Email', { exact: true }).fill('wrong@example.test');
  await invitee.getByLabel('Password', { exact: true }).fill(password);
  await invitee.getByLabel('Invitation code').fill(code);
  await invitee.getByRole('button', { name: 'Create account', exact: true }).click();
  await expect(invitee.getByRole('alert')).toContainText('a valid unused invitation');
  assert.ok(!(await invitee.getByRole('alert').textContent()).includes(code));
  await invitee.getByLabel('Email', { exact: true }).fill('joining@example.test');
  const response = invitee.waitForResponse((res) => res.url() === origin + registerPath);
  await invitee.getByRole('button', { name: 'Create account', exact: true }).click();
  const created = await response;
  assert.equal(created.status(), 201);
  assert.equal((await created.json()).user.is_admin, false);
  // The landing route redirects authenticated users to their dashboard.
  // Wait for the destination, not the transient landing URL.
  await expect(invitee).toHaveURL(new URL('/dashboard', origin).href);
  await expect(invitee.getByRole('heading', { name: 'joining', exact: true })).toBeVisible();
  assert.ok(!invitee.url().includes(code));
  await admin.getByRole('button', { name: 'Refresh invitations' }).click();
  await expect(admin.getByRole('list', { name: 'Registration invitations' }).getByText('used', { exact: true })).toBeVisible();
  console.log(`SourceLab invite-only registration passed end to end at ${rawWidth}px ${colorScheme}.`);
} finally {
  await browser.close();
}
