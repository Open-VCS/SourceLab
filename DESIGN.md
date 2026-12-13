# SourceLab interface

SourceLab is a self-hosted forge for Lore repositories. The default design uses a warm paper canvas, graphite type, and a vermilion mark made of three stacked layers. A project’s name and owner, current location, and next action should be visible together. Keep repository names, revision IDs, file paths and permission states legible at high information density.

## Entry and identity

Open **Instance administration → Settings → Server settings → Instance**. The **Unauthenticated landing page** selector offers four modes.

| Mode | Visitor experience |
| --- | --- |
| Sign In | Opens the instance sign-in form. This is the schema default, including when an existing configuration lacks the setting. |
| Product Showcase | Shows the illustrated introduction, repository directory link and permitted account actions. Choose this for a public demo. |
| Explore Repositories | Opens the public directory with search and pagination. This uses the public scope of repository search. |
| Custom Markdown | Renders public content using the existing Markdown viewer. Blank content falls back to sign-in. |

The root URL sends signed-in users to their personal dashboard. Mandatory authentication and web-policy acceptance take precedence. The registration form handles invitations. Keep the instance name and icon in shared chrome, including the sign-in flow. Never put internal information in the public Markdown field.

## Themes and account choices

Open **Instance administration → Appearance → Themes**. Check a theme in the library to enable it. Select an enabled default and choose System, Light or Dark. The default stays enabled. To remove it, select another default first. Enforcing the theme also enforces the selected color scheme. System follows the browser's color preference.

SourceLab, Graphite, Midnight, Nord, Dracula and Forest are built in. Duplicate any theme to edit a separate copy. Use **New theme** to start with SourceLab. The two previews show light and dark variants together. Only **Save changes** publishes the draft. Reload discards local changes. The editor uses the revision of the instance configuration to prevent overwriting concurrent edits.

Export downloads one JSON theme. Import creates an independent custom theme with a new ID. The format accepts two named palettes of six-digit hex colors, a typeface from a fixed list, and bounded numeric controls. CSS, HTML, remote fonts and unknown properties are rejected. The catalog supports 32 custom themes and up to 48 KiB. Back up the instance TOML with the rest of the deployment.

Signed-in users can choose permitted options under **Account → Settings → Appearance**. The user record persists these choices across sessions and devices. Disabled or removed themes fall back to the instance default. Signed-out pages use the instance policy.

## Design tokens

The app shell loads the fallback and structural tokens in [app.css](apps/web/src/app.css). [themes.ts](apps/web/src/lib/themes.ts) generates the same semantic properties for the document and the theme editor previews. Use these names in component styles.

| Tokens | Purpose |
| --- | --- |
| `--color-canvas`, `--color-surface-1` through `--color-surface-3` | Page, primary surface and nested surfaces |
| `--color-ink-1` through `--color-ink-3` | Titles, body and supporting text |
| `--brand`, `--brand-ink` | Identity marks and their contrasting foreground |
| `--color-signal-1`, `--color-signal-2`, `--color-surface-selected` | Links, focus, action and selection states |
| `--color-status-error`, `--color-status-attention`, `--color-diff-add` | Error, attention and addition, always paired with a label or symbol |
| `--font-ui`, `--font-mono`, `--type-body`, `--type-meta`, `--type-code` | Local variable type, interface copy and source text |
| `--space-1` through `--space-20` | Spacing on a four-pixel base scaled by theme density |
| `--border-width`, `--color-line-1`, `--color-line-2` | Separators and stronger control boundaries |
| `--radius-control`, `--radius-panel`, `--radius-pill` | Controls, panels and status badges |
| `--glass-shadow`, `--glass-edge`, `--glass-tint` | Elevation and overlay opacity |

Keep syntax, data visualization and document colors distinct from navigation state. Verify custom palettes in both previews. Check contrast for text, buttons, borders, and focus indicators before publishing.

## Navigation

The workspace grid runs from the left edge of the viewport. Constrain the reading width inside the content column. Keep the project identity in the rail as content scrolls. The shared shell is in [rail.css](apps/web/src/rail.css) and [RailContext.svelte](apps/web/src/lib/components/RailContext.svelte).

- **Personal workspace** groups destinations under Workspace, My queue and Planning. Counts use live work data.
- **Repository** keeps Plan, Code and project tools in one navigation landmark. The compact rail opens keyboard-accessible flyouts. Escape returns focus to the opener.
- **Administration** groups tools by task. Activating a collapsed category expands the rail.
- **Mobile** uses disclosure buttons above the content. Keep long project names from pushing actions beyond the screen. Code and wide tables can scroll inside their own regions.

Use genuine links for destinations, buttons for actions, and `aria-current` for the current location. Preserve keyboard focus across navigation changes. Every icon-only control needs an accessible name. Empty states explain what can happen next without inventing repository data.

## Motion and feedback

[motion.css](apps/web/src/motion.css) owns durations, easing and motion policy. Use `--motion-fast` for hover, `--motion-normal` for surfaces, `--motion-panel` for navigation, and `--motion-feedback` for confirmation. Prefer transforms and opacity. Keep navigation and mutations independent of animation completion.

Use the [feedback action](apps/web/src/lib/feedback.ts) on boolean or numeric state to animate subsequent changes. Use `data-success` on confirmed copy actions. Keep the accessible label, pressed state, count or status message accurate when all animation is removed.

Full enables interaction feedback. Reduced shortens fades and removes travel and looping effects. Disabled suppresses animations and transitions instance-wide when selected by the administrator. The system reduced-motion preference suppresses animations even when Full is selected. When personal motion overrides are permitted, users can save their own choice in account settings.
