import { expect, test } from './fixture';
import type { ReviewDraft, ReviewReply, ReviewThread } from '../../src/lib/api/review-threads';

const pull = '00000000-0000-4000-8000-000000000064';
const actor = '00000000-0000-4000-8000-000000000062';
const repo = '00000000-0000-4000-8000-000000000060';
const base = 'a'.repeat(64);
const head = 'b'.repeat(64);
const oldHead = 'c'.repeat(64);
const occurredAt = '2026-12-08T13:00:00Z';
const path = `**/api/v1/user/work/pulls/${pull}`;
const description = { author: 'fern', author_id: actor, occurred_at: occurredAt };
const original: ReviewThread = {
  ...description, id: 'prior', body: 'Prior pin, never attach to the new line.',
  anchor: { path: 'src/game.cpp', side: 'head', start_line: 7, end_line: 7 },
  base_revision: base, head_revision: oldHead, resolved_at: null, resolved_by: null, can_resolve: true,
};

for (const [width, colorScheme] of [[390, 'dark'], [1440, 'light']] as const) {
  test(`production surface publishes direct and pending comments on pinned line ranges at ${width}px`, async ({ page, context, baseURL }, testInfo) => {
    if (!baseURL) throw Error('Preview URL is required');
    await page.setViewportSize({ width, height: 900 });
    await page.emulateMedia({ colorScheme });
    await context.addCookies([{ name: 'sourcelab_csrf', value: 'fixture-csrf', url: baseURL }]);
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user: { id: actor, username: 'fern', email: 'fern@example.test' } } }));
    await page.route('**/api/v1/instance', (route) => route.fulfill({ json: { name: 'SourceLab', default_repository_visibility: 'private', allow_public_registration: true } }));
    await page.route('**/api/v1/user/work/items?*', (route) => route.fulfill({ json: { items: [], counts: {}, next_offset: null } }));
    await page.route('**/api/v1/user/work/todos?*', (route) => route.fulfill({ json: { items: [], total: 0, next_offset: null } }));
    await page.route('**/api/v1/user/work/recent', (route) => route.fulfill({ status: 204 }));
    await page.route('**/api/v1/user/work/todos/status?*', (route) => route.fulfill({ json: { saved: false } }));
    await page.route(path, (route) => route.fulfill({ json: {
      id: pull, kind: 'pull', state: 'open', title: 'Review renderer changes', description: '',
      repository: 'river/renderer', repository_id: repo, repository_href: '/river/renderer',
      href: `/dashboard/pulls/${pull}`, occurred_at: occurredAt, source_branch: 'fix-renderer', target_branch: 'main',
      can_manage_people: false, assignees: [], reviewers: [], base_revision: base, head_revision: head,
    } }));
    const verdict = width === 1440 ? 'approve' : 'request_changes';
    const summary = 'Tested renderer changes.';
    let publishedReview = false;
    await page.route(`${path}/discussion?*`, (route) => route.fulfill({ json: {
      can_comment: true, can_review: true, next_offset: null,
      items: publishedReview ? [{ ...description, id: 'review-event', kind: 'review', verdict, body: `**${summary}**` }] : [],
      summary: { approved: publishedReview && verdict === 'approve' ? 1 : 0, changes_requested: publishedReview && verdict === 'request_changes' ? 1 : 0 },
    } }));
    let comparisons = 0;
    await page.route(`**/api/v1/repos/${repo}/compare?*`, (route) => {
      comparisons++;
      expect(new URL(route.request().url()).searchParams.get('review_hunks')).toBe('true');
      return route.fulfill({ json: { base, head, files_changed: 2, additions: 3, deletions: 1, files: [{
        path: 'src/game.cpp', action: 'keep', binary: false, additions: 3, deletions: 1,
        patch: '--- src/game.cpp@1\n+++ src/game.cpp@2\n@@ -5,3 +6,4 @@\n context\n-const int old = 1;\n+const int fresh = 2;\n+const char* next = "string";\n context\n@@ -14,0 +15,1 @@\n+return;\n',
        review_hunks: [{ base_start: 5, head_start: 6, base_count: 3, head_count: 4 }, { base_start: 14, head_start: 15, base_count: 0, head_count: 1 }],
      }, {
        path: 'assets/textures/light #1.png', action: 'add', binary: true, additions: 0, deletions: 0, patch: 'Binary files differ',
      }] } });
    });
    const reviewed = new Set<string>();
    await page.route(`${path}/reviewed-files**`, (route) => {
      const request = route.request();
      if (request.method() === 'GET') {
        const query = new URL(request.url()).searchParams;
        expect(query.get('base_revision')).toBe(base);
        expect(query.get('head_revision')).toBe(head);
        return route.fulfill({ json: { reviewed: [...reviewed], can_mark: true } });
      }
      expect(request.method()).toBe('PUT');
      expect(request.headers()['x-csrf-token']).toBe('fixture-csrf');
      const changes = request.postDataJSON();
      expect(changes.base_revision).toBe(base);
      expect(changes.head_revision).toBe(head);
      expect(['src/game.cpp', 'assets/textures/light #1.png']).toContain(changes.path);
      if (changes.reviewed) reviewed.add(changes.path);
      else reviewed.delete(changes.path);
      return route.fulfill({ json: { path: changes.path, reviewed: changes.reviewed } });
    });
    let thread: ReviewThread | undefined;
    const replies: ReviewReply[] = [];
    let drafts: ReviewDraft[] = [{ id: 'stale', version: 'v-old', body: 'Private note on old revision',
      anchor: original.anchor, base_revision: base, head_revision: oldHead }];
    const published: ReviewThread[] = [];
    let saved = 0;
    let submissions = 0;
    await page.route(`${path}/review-drafts**`, (route) => {
      const request = route.request();
      const method = request.method();
      const url = new URL(request.url());
      if (method === 'GET') return route.fulfill({ json: { items: drafts, can_save: true, can_comment: true, can_review: true } });
      expect(request.headers()['x-csrf-token']).toBe('fixture-csrf');
      if (method === 'DELETE') {
        expect(url.pathname).toMatch(/\/review-drafts\/stale$/);
        drafts = drafts.filter(({ id }) => id !== 'stale');
        return route.fulfill({ status: 204 });
      }
      if (method === 'PATCH') {
        const { body, version } = request.postDataJSON();
        const existing = drafts.find(({ id }) => url.pathname.endsWith(`/${id}`));
        if (!existing) throw Error('Expected draft for edit');
        expect(version).toBe(existing.version);
        const off = { ...existing, body, version: 'edited' };
        drafts = drafts.map((draft) => draft.id === off.id ? off : draft);
        return route.fulfill({ json: off });
      }
      if (url.pathname.endsWith('/publish')) {
        expect(method).toBe('POST');
        expect(request.postDataJSON()).toEqual({
          drafts: [{ id: 'pending-1', version: 'edited' }, { id: 'pending-2', version: 'v-new' }],
          review: { body: `**${summary}**`, verdict, base_revision: base, head_revision: head },
        });
        if (++submissions === 1) return route.fulfill({ status: 409, json: { error: 'The pending review changed' } });
        for (const draft of drafts) {
          published.push({ ...description, ...draft, id: `published-${draft.id}`, resolved_at: null, resolved_by: null, can_resolve: true });
        }
        drafts = [];
        publishedReview = true;
        return route.fulfill({ status: 201, json: { items: published } });
      }
      expect(method).toBe('POST');
      const draft = { ...request.postDataJSON(), id: `pending-${++saved}`, version: 'v-new' };
      expect(draft.base_revision).toBe(base);
      expect(draft.head_revision).toBe(head);
      expect(draft.anchor).toEqual({ path: 'src/game.cpp', side: saved === 1 ? 'base' : 'head', start_line: saved === 1 ? 6 : 7, end_line: saved === 1 ? 6 : 8 });
      drafts.push(draft);
      return route.fulfill({ status: 201, json: draft });
    });
    await page.route(`${path}/review-threads**`, (route) => {
      const request = route.request();
      const method = request.method();
      const url = new URL(request.url());
      if (method !== 'GET') expect(request.headers()['x-csrf-token']).toBe('fixture-csrf');
      if (url.pathname.endsWith('/replies')) {
        if (method === 'POST') {
          const reply = { ...description, id: 'reply', body: request.postDataJSON().body };
          replies.push(reply);
          return route.fulfill({ status: 201, json: reply });
        }
        return route.fulfill({ json: { items: replies, next_offset: null } });
      }
      if (method === 'PATCH' && thread) {
        const resolved = request.postDataJSON().resolved;
        thread = { ...thread, resolved_at: resolved ? occurredAt : null, resolved_by: resolved ? actor : null };
        return route.fulfill({ json: { resolved_at: thread.resolved_at, resolved_by: thread.resolved_by } });
      }
      if (method === 'POST') {
        const input = request.postDataJSON();
        expect(input).toEqual({
          base_revision: base, head_revision: head, body: '**Check the new branch**',
          anchor: { path: 'src/game.cpp', side: 'head', start_line: 7, end_line: 8 },
        });
        thread = { ...description, ...input, id: 'thread', resolved_at: null, resolved_by: null, can_resolve: true };
        return route.fulfill({ status: 201, json: thread });
      }
      return route.fulfill({ json: { can_comment: true, items: [...(thread ? [original, thread] : [original]), ...published], next_offset: null } });
    });

    let suggestion = { exists: false, replacement: '', can_suggest: true, can_apply: false, applied_revision: '' };
    let tryApply = false;
    await page.route(`${path}/review-threads/thread/suggestion**`, (route) => {
      const request = route.request();
      if (request.method() === 'GET') return route.fulfill({ json: suggestion });
      expect(request.headers()['x-csrf-token']).toBe('fixture-csrf');
      if (new URL(request.url()).pathname.endsWith('/apply')) {
        if (!tryApply) {
          tryApply = true;
          return route.fulfill({ status: 409, json: { error: 'The source branch changed' } });
        }
        suggestion = { ...suggestion, can_apply: false, applied_revision: 'd'.repeat(64) };
        return route.fulfill({ json: suggestion });
      }
      expect(request.postDataJSON()).toEqual({ replacement: '  use_renderer();\n  notify();' });
      suggestion = { ...suggestion, exists: true, can_suggest: false, can_apply: true, replacement: request.postDataJSON().replacement };
      return route.fulfill({ status: 201, json: suggestion });
    });

    await page.goto(`/dashboard/pulls/${pull}`);
    await page.getByRole('button', { name: 'Changes', exact: true }).click();
    const changed = page.getByRole('navigation', { name: 'Changed files' });
    const binary = changed.getByRole('link', { name: /light #1\.png/ });
    await expect(binary).toBeVisible();
    const binaryMark = changed.getByRole('button', { name: 'Reviewed: assets/textures/light #1.png' });
    await expect(page.getByText('Your review: 0 of 2 files reviewed')).toBeVisible();
    await binaryMark.click();
    await expect(binaryMark).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByText('Your review: 1 of 2 files reviewed')).toBeVisible();
    const assets = changed.locator('summary', { hasText: 'assets/textures' });
    await assets.click();
    await expect(binary).not.toBeVisible();
    await assets.click();
    await binary.click();
    const fragment = await binary.getAttribute('href');
    expect(new URL(page.url()).hash).toBe(fragment);
    await expect(page.getByRole('region', { name: 'assets/textures/light #1.png' })).toBeInViewport();
    await page.reload();
    await expect(page.getByRole('button', { name: 'Changes', exact: true })).toHaveAttribute('aria-pressed', 'true');
    await expect(binaryMark).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByRole('region', { name: 'assets/textures/light #1.png' })).toBeInViewport();
    const alreadyCompared = comparisons;
    await changed.getByRole('link', { name: /game\.cpp/ }).click();
    const split = page.getByRole('button', { name: 'Side by side' });
    const unified = page.getByRole('button', { name: 'Unified' });
    await expect(width === 1440 ? split : unified).toHaveAttribute('aria-pressed', 'true');
    const codeFile = page.getByRole('region', { name: 'src/game.cpp', exact: true });
    if (width === 390) {
      const body = codeFile.locator('.diff-body');
      expect(await body.evaluate((el) => el.scrollWidth <= el.clientWidth + 1)).toBe(true);
    }
    const screenshot = testInfo.outputPath(`default-review-${width}.png`);
    await codeFile.screenshot({ path: screenshot });
    await testInfo.attach('Default review layout', { path: screenshot, contentType: 'image/png' });
    await unified.click();
    const whitespace = page.getByRole('button', { name: 'Show whitespace' });
    await whitespace.click();
    const addedCode = page.locator('.diff-line--add code').filter({ hasText: 'fresh' });
    expect(await addedCode.textContent()).toBe('const int fresh = 2;');
    await expect(addedCode.locator('.spaces').first()).toBeVisible();
    await whitespace.click();
    await expect(addedCode.locator('.spaces')).toHaveCount(0);
    await expect(page.locator('.diff-line--add .hljs-string')).toHaveText('"string"');
    await expect(page.getByRole('button', { name: 'Comment on src/game.cpp, old line 6' })).toBeVisible();
    const newLine = page.getByRole('button', { name: 'Comment on src/game.cpp, new line 7' });
    const cancelComment = page.getByRole('button', { name: 'Cancel comment' });
    const inlineInput = page.getByLabel('Inline comment', { exact: true });
    await newLine.press('Enter');
    await expect(inlineInput).toBeFocused();
    await inlineInput.fill('Discard this keyboard draft.');
    await cancelComment.press('Enter');
    await expect(inlineInput).toHaveCount(0);
    await expect(newLine).toBeFocused();
    expect(submissions).toBe(0);
    expect(saved).toBe(0);
    expect(thread).toBeUndefined();

    await newLine.press('Enter');
    await expect(inlineInput).toBeFocused();
    await expect(inlineInput).toHaveValue('');
    await split.click();
    await expect(split).toHaveAttribute('aria-pressed', 'true');
    await cancelComment.press('Enter');
    await expect(inlineInput).toHaveCount(0);
    await expect(newLine).toBeFocused();
    await unified.click();
    await newLine.press('Enter');
    await expect(inlineInput).toBeFocused();
    await page.getByLabel('Through line').fill('8');
    const inline = page.getByLabel('Inline comment', { exact: true });
    await inline.fill('Check the new branch');
    await inline.selectText();
    const editor = page.getByRole('region', { name: 'src/game.cpp', exact: true });
    await expect(editor.getByRole('button', { name: 'Bold' })).toBeVisible();
    await editor.getByRole('button', { name: 'Bold' }).click();
    const preview = editor.getByRole('button', { name: 'Preview', exact: true });
    await preview.click();
    await expect(editor.getByRole('region', { name: 'Inline comment preview' }).locator('strong')).toHaveText('Check the new branch');
    await preview.click();
    await expect(inline).toBeFocused();
    await split.click();
    await expect(split).toHaveAttribute('aria-pressed', 'true');
    const changeNav = page.getByRole('group', { name: 'Navigate changes in src/game.cpp' });
    await expect(changeNav.getByRole('button', { name: 'Previous change' })).toBeDisabled();
    await expect(page.locator('.pane-headings')).toContainText('Before aaaaaaaa');
    await expect(page.locator('.pane-headings')).toContainText('After bbbbbbbb');
    await changeNav.getByRole('button', { name: 'Next change' }).press('Enter');
    await expect(changeNav.getByRole('combobox')).toHaveValue('2');
    await expect(page.locator('.selected .diff-line--add code')).toHaveText('return;');
    await expect(changeNav.getByRole('button', { name: 'Next change' })).toBeDisabled();
    await changeNav.getByRole('combobox').selectOption('1');
    const blocks = page.locator('.split-review [data-change]');
    await expect(blocks).toHaveCount(2);
    await expect(blocks.first().locator('.ribbon.curve')).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    await expect(page.locator('.diff-pane--base .hljs-type').first()).toHaveText('const');
    await expect(page.getByLabel('Inline comment', { exact: true })).toHaveValue('**Check the new branch**');
    await expect(page.getByLabel('Through line')).toHaveValue('8');
    const replacement = page.locator('.diff-pair').filter({
      has: page.getByRole('button', { name: 'Comment on src/game.cpp, old line 6' }),
    });
    await expect(replacement.getByRole('button', { name: 'Comment on src/game.cpp, new line 7' })).toBeVisible();
    await page.getByRole('button', { name: 'Post inline comment' }).click();
    const item = page.getByRole('article', { name: 'Review thread on src/game.cpp, lines 7–8' });
    await expect(item.locator('strong', { hasText: 'Check the new branch' })).toBeVisible();
    await item.getByRole('button', { name: 'Code suggestion' }).click();
    await item.getByLabel('Replacement for the selected lines').fill('  use_renderer();\n  notify();');
    await item.getByRole('button', { name: 'Post suggestion' }).click();
    await expect(item.getByText('Suggested replacement', { exact: true })).toBeVisible();
    await expect(item.locator('pre')).toHaveText('  use_renderer();\n  notify();', { useInnerText: false });
    await item.getByRole('button', { name: 'Apply suggestion' }).click();
    await item.getByRole('button', { name: 'Confirm apply' }).click();
    await expect(item.getByRole('alert')).toHaveText('The source branch changed');
    await item.getByRole('button', { name: 'Confirm apply' }).click();
    await expect(item.getByText('Refresh the pull request', { exact: false })).toBeVisible();
    await item.getByRole('button', { name: 'Hide suggestion' }).click();
    await item.getByRole('button', { name: 'Show replies' }).click();
    await item.getByLabel('Reply', { exact: true }).fill('Adjusted on the branch.');
    await unified.click();
    await expect(page.locator('.diff-line--add .hljs-string')).toHaveText('"string"');
    await expect(item).toHaveCount(1);
    await item.getByRole('button', { name: 'Show replies' }).click();
    await expect(item.getByLabel('Reply', { exact: true })).toHaveValue('Adjusted on the branch.');
    await item.getByLabel('Reply', { exact: true }).selectText();
    await item.getByRole('button', { name: 'Italic' }).click();
    await item.getByRole('button', { name: 'Preview' }).click();
    await expect(item.getByRole('region', { name: 'Reply preview' }).locator('em')).toHaveText('Adjusted on the branch.');
    await item.getByRole('button', { name: 'Post reply' }).click();
    await expect(item.getByLabel('Reply', { exact: true })).toHaveValue('');
    await expect(item.locator('em')).toHaveText('Adjusted on the branch.');
    await expect(item.getByText('Adjusted on the branch.')).toBeVisible();
    await item.getByRole('button', { name: 'Resolve thread' }).click();
    await expect(item.getByText('Resolved', { exact: true })).toBeVisible();
    await split.click();
    await expect(item.getByText('Resolved', { exact: true })).toBeVisible();
    await item.getByRole('button', { name: 'Reopen thread' }).click();
    await expect(item.getByText('Resolved', { exact: true })).toHaveCount(0);
    await expect(page.getByRole('region', { name: 'Threads outside the displayed diff' }).getByText('Prior pin, never attach to the new line.')).toBeVisible();
    const codeMark = page.getByRole('region', { name: 'src/game.cpp', exact: true }).getByRole('button', { name: 'Reviewed: src/game.cpp' });
    await codeMark.click();
    await expect(changed.getByRole('button', { name: 'Reviewed: src/game.cpp' })).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByText('Your review: 2 of 2 files reviewed')).toBeVisible();
    await codeMark.click();
    await expect(page.getByText('Your review: 1 of 2 files reviewed')).toBeVisible();
    const pending = page.getByRole('region', { name: /Pending inline comments/ });
    await expect(pending.getByText('Older revision', { exact: true })).toBeVisible();
    await page.getByRole('button', { name: 'Pending comments', exact: true }).click();
    await expect(pending).toBeFocused();
    const railBounds = await pending.boundingBox();
    const diffBounds = await page.getByRole('region', { name: 'src/game.cpp', exact: true }).boundingBox();
    if (!railBounds || !diffBounds) throw Error('The review rail and diff must be laid out');
    if (width === 1440) expect(railBounds.x).toBeGreaterThanOrEqual(diffBounds.x + diffBounds.width);
    else expect(railBounds.y + railBounds.height).toBeLessThan(diffBounds.y);
    await expect(pending.getByRole('button', { name: 'Submit review' })).toHaveCount(0);
    await pending.getByRole('button', { name: 'Discard pending comment' }).click();
    await expect(pending.getByText(/No pending comments/)).toBeVisible();
    await pending.getByRole('button', { name: 'Start review' }).click();
    await expect(pending.getByRole('heading', { name: 'Submit your review' })).toBeFocused();
    await expect(pending.getByRole('radio', { name: 'Comment', exact: true })).toBeChecked();
    await expect(pending.getByRole('button', { name: 'Submit review' })).toBeDisabled();
    await pending.getByRole('button', { name: 'Continue review' }).click();
    await expect(pending.getByRole('status')).toContainText('Choose a diff line');
    await expect(page.getByRole('button', { name: /^Comment on src\/game.cpp/ }).first()).toBeFocused();
    await page.getByRole('button', { name: 'Comment on src/game.cpp, old line 6' }).click();
    await page.getByLabel('Inline comment', { exact: true }).fill('Private old line note');
    await page.getByRole('button', { name: 'Save pending comment' }).click();
    await expect(pending.getByText('Private old line note', { exact: true })).toBeVisible();
    await expect(page.getByRole('article', { name: /Review thread on/ }).getByText('Private old line note')).toHaveCount(0);
    await pending.getByRole('button', { name: 'Edit pending comment' }).click();
    await pending.getByLabel('Pending comment', { exact: true }).fill('Edited private line note');
    await pending.getByLabel('Pending comment', { exact: true }).selectText();
    await pending.getByRole('button', { name: 'Inline code' }).click();
    await pending.getByRole('button', { name: 'Preview' }).click();
    await expect(pending.getByRole('region', { name: 'Pending comment preview' }).locator('code')).toHaveText('Edited private line note');
    await pending.getByRole('button', { name: 'Save edit' }).click();
    await expect(pending.getByRole('region', { name: 'Pending comment preview' })).toHaveCount(0);
    await expect(pending.locator('code', { hasText: 'Edited private line note' })).toBeVisible();
    await expect(pending.getByText('Edited private line note', { exact: true })).toBeVisible();
    await page.getByRole('button', { name: 'Comment on src/game.cpp, new line 7' }).click();
    await page.getByLabel('Through line').fill('8');
    await page.getByLabel('Inline comment', { exact: true }).fill('Private range note');
    await page.getByRole('button', { name: 'Save pending comment' }).click();
    await expect(pending.getByText('New lines 7–8', { exact: true })).toBeVisible();
    expect(comparisons).toBe(alreadyCompared);
    await page.reload();
    await expect(pending.getByText('Private range note', { exact: true })).toBeVisible();
    await pending.getByRole('button', { name: 'Finish review' }).click();
    await pending.getByRole('radio', { name: width === 1440 ? 'Approve' : 'Request changes', exact: true }).check();
    const reviewSummary = pending.getByRole('textbox', { name: 'Summary (optional)' });
    await reviewSummary.fill(summary);
    await reviewSummary.selectText();
    await pending.getByRole('button', { name: 'Bold' }).click();
    await pending.getByRole('button', { name: 'Preview' }).click();
    await expect(pending.getByRole('region', { name: 'Summary (optional) preview' }).locator('strong')).toHaveText(summary);
    await pending.getByRole('button', { name: 'Preview' }).click();
    const submit = pending.getByRole('button', { name: 'Submit review' });
    await submit.click();
    await expect(pending.getByRole('alert')).toHaveText('The pending review changed');
    await expect(reviewSummary).toHaveValue(`**${summary}**`);
    await expect(pending.getByText('Private range note', { exact: true })).toBeVisible();
    await expect(page.getByRole('article', { name: /Review thread on/ }).getByText('Private range note')).toHaveCount(0);
    await submit.click();
    await expect(pending.getByText('No pending comments.')).toBeVisible();
    await expect(page.getByText(width === 1440 ? 'Approval submitted. Published 2 inline comments.' : 'Changes requested. Published 2 inline comments.', { exact: true })).toBeVisible();
    expect(submissions).toBe(2);
    await expect(page.getByRole('article', { name: /Review thread on/ }).getByText('Edited private line note')).toBeVisible();
    await expect(page.getByRole('article', { name: /Review thread on/ }).getByText('Private range note')).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    await page.getByRole('button', { name: 'Conversation', exact: true }).click();
    await expect(page.getByRole('region', { name: 'Discussion' }).getByText(summary, { exact: true })).toBeVisible();
  });
}
