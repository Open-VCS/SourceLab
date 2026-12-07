# Creating and discussing issues

Open the repository's **Issues** tab and choose **New issue**. The composer
opens over the issue list, leaving the current search, filters, and scroll
position in place. Choose **Cancel**, press Esc, or use the close button to
return to the list; reopening the modal on that page restores the in-memory
draft. The `/OWNER/REPO/issues/new` route still works as a direct link and uses
the same form.

Use the formatting controls in **Write** to insert Markdown, or type Markdown
directly. **Preview** shows the same rendering used after saving. Formatting
includes headings, bold, italic, strikethrough, quotes, bullet lists, links,
inline code, code blocks, and tables. Issue comments have the same editor and
preview. Raw HTML is displayed as text, not executed.

With repository write permission, select one or more existing labels, pick
an open milestone, or assign yourself or another registered user before
creating the issue. These fields are optional, and save together with the
issue in one transaction. Reporters can still create a title and description
without setting metadata they cannot edit. Archived repositories do not
accept new issues.

To exercise issue creation and discussion in the browser suite, run
`npx playwright test --project=preview --grep 'issue composer|Markdown issue comment'`
from `apps/web` after installing Playwright Chromium.
