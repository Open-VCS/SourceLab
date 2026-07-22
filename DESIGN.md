# SourceLab forge UI design contract

## 1. Product posture

SourceLab is a calm, exact, Lore-first forge for people who need to find a repository, understand its current state, and move into source work without ceremony. The interface is an operational workbench: information order and density carry the hierarchy, compact controls make actions discoverable, and quiet tonal surfaces keep attention on repository content. SourceLab is both hosted and self-managed; the UI must never imply a workflow that the current Lore or SourceLab contract cannot perform.

The signature is **quiet repository depth**: a near-black canvas, cyan system signals, compact monospace repository data, and horizontal information bands that become a readable single column on small screens.

## 2. Visual references and allowed deviations

The supplied GitHub marketing homepage screenshot is the primary landing reference. It establishes the long-form cinematic marketing rhythm: centered hero, full-bleed deep blue/teal atmosphere, illuminated live-DOM product frame, factual capability strip, alternating feature stories, and a substantial closing CTA. The implementation must reproduce that information hierarchy and responsive intent without copying its logos, Octocat, customer logos, trademarked copy, exact assets, or claims.

The stable reference captures are structural references for the forge surface:

- `.omo/evidence/reference/forgejo-landing-2560x1280.png` establishes the landing order: global shell, left-aligned proposition, restrained supporting copy, deliberate actions, and feature/value content with generous breathing room.
- `.omo/evidence/reference/forgejo-repository-1440x1000.png` establishes forge order: global navigation, owner/repository identity, repository tabs, branch/path controls, dense file rows, and documentation below the tree.

The references are used for information architecture, density, responsive intent, and surface hierarchy. Allowed deviations are mandatory where SourceLab differs: use the SourceLab wordmark and teal/cyan signal ramp; use Lore terminology and truthful showcase labels; use neutral system or project-owned icons; and adapt controls to supported SourceLab workflows. Do not copy Forgejo logos, marks, orange palette, illustrations, fonts, text, screenshots, or trademarked assets. Do not reproduce a pixel-identical brand clone.

Reference priorities, in order: information order and density; dark surface and border hierarchy; compact controls and file rows; responsive collapse. Landing layouts may be more spacious than repository layouts, but both use the same shell and token system.

## 3. Token system

All visual values must resolve to a token here. The base spacing unit is 4px. The default forge theme is dark and tonal. The marketing landing is explicitly permitted to use documented, tokenized deep-blue/teal gradients and restrained glows for atmosphere and product illumination; these are marketing-only and must not leak into operational forge surfaces.

### Color

| Role | Token | Value | Use |
| --- | --- | --- | --- |
| Canvas | `--color-canvas` | `#0b0d10` | Page background |
| Surface / primary | `--color-surface-1` | `#11151a` | Shell bands, repository header |
| Surface / inset | `--color-surface-2` | `#0f1216` | File tree, inputs, README inset |
| Surface / raised | `--color-surface-3` | `#171d23` | Menus, focused rows, raised controls |
| Surface / selected | `--color-surface-selected` | `#1b2b30` | Active navigation and selected rows |
| Ink / primary | `--color-ink-1` | `#f0f3f5` | Headings, names, primary actions |
| Ink / secondary | `--color-ink-2` | `#b1bcc3` | Body and repository descriptions |
| Ink / muted | `--color-ink-3` | `#7d8992` | Metadata, timestamps, helper copy |
| Ink / disabled | `--color-ink-disabled` | `#56616a` | Disabled controls and unavailable data |
| Line / default | `--color-line-1` | `#242b32` | Dividers and default borders |
| Line / emphasized | `--color-line-2` | `#34414a` | Control borders and active boundaries |
| Signal / primary | `--color-signal-1` | `#64d8cb` | Links, focus, healthy state, active indicator |
| Signal / hover | `--color-signal-2` | `#8be7de` | Hovered links and controls |
| Signal / subdued | `--color-signal-subtle` | `#214945` | Selected signal surface |
| Status / attention | `--color-status-attention` | `#e9b872` | Pending, review-needed, warning |
| Status / error | `--color-status-error` | `#f07878` | Failed, destructive, invalid |
| Status / info | `--color-status-info` | `#8bb8e8` | Informational metadata |

Signal colors always pair with a text label, icon, or shape. Accent is interactive or semantic, never decoration. Primary body text must meet WCAG AA contrast; primary headings target AAA. No product component may add a color without extending this table first.

### Typography

Primary: `Inter, ui-sans-serif, system-ui, -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif`. Mono: `ui-monospace, SFMono-Regular, Menlo, Consolas, monospace`. Maximum two families. Body text is never below 14px.

| Token | Size / line height | Weight | Use |
| --- | --- | --- | --- |
| `--type-display` | `48px / 1.08` | 650 | Landing proposition |
| `--type-title` | `32px / 1.15` | 650 | Page and repository title |
| `--type-heading` | `24px / 1.25` | 650 | Section and README heading |
| `--type-subheading` | `18px / 1.35` | 600 | Card and panel heading |
| `--type-body-lg` | `17px / 1.6` | 400 | Landing lead |
| `--type-body` | `14px / 1.55` | 400 | Default UI and copy |
| `--type-meta` | `13px / 1.4` | 400 | Commit messages and descriptions |
| `--type-caption` | `12px / 1.35` | 500 | Metadata and helper text |
| `--type-overline` | `11px / 1.2` | 600 | Uppercase system labels |
| `--type-code` | `13px / 1.45` | 400 | Paths, branches, hashes, clone URLs |

### Spacing, shape, elevation, and layering

| Token | Value | Use |
| --- | --- | --- |
| `--space-1` | 4px | Icon-to-label and tight gaps |
| `--space-2` | 8px | Inline groups and compact row padding |
| `--space-3` | 12px | Control padding and metadata groups |
| `--space-4` | 16px | Standard row/card padding |
| `--space-5` | 20px | Panel inner rhythm |
| `--space-6` | 24px | Section and repository header padding |
| `--space-8` | 32px | Content group separation |
| `--space-10` | 40px | Major section separation |
| `--space-12` | 48px | Responsive page rhythm |
| `--space-16` | 64px | Landing hero rhythm |
| `--space-20` | 80px | Wide landing section separation |

Use `--radius-control: 6px`, `--radius-panel: 8px`, and `--radius-pill: 999px` only for tags/statuses. Use 1px borders with `--color-line-1` by default and `--color-line-2` when emphasis is required. The depth strategy is **tonal-shift plus borders**: no drop shadows. Layering is `--z-base: 0`, `--z-sticky: 10`, `--z-popover: 20`, `--z-modal: 30`; no arbitrary z-index values.

## 4. Layout and responsive behavior

The app shell is full-width with a centered content container. Use `--layout-wide: 1280px` for landing content, `--layout-forge: 1120px` for repository work, and `--layout-reading: 760px` for README text. Desktop shell padding is 24px; mobile padding is 16px. Navigation is a single line up to the `--breakpoint-collapse: 900px` threshold.

Breakpoints: `sm: 640px`, `md: 768px`, `lg: 1024px`, `xl: 1280px`. Below 1024px, secondary navigation may collapse into an overflow control. Below 900px, the global nav becomes a compact menu and repository tabs become horizontally scrollable without wrapping. Below 768px, multi-column landing content stacks, metadata strips wrap into two columns, and the README metadata panel moves below the document. Below 640px, controls fill available width, clone controls stack, file-row commit metadata may truncate or move below the name, and no interaction requires horizontal page scrolling.

The repository order is fixed: app shell → repository identity/actions → repository tabs → description/topics → metadata panel → branch/path/search controls → clone control → latest commit strip → file rows → README surface. The landing order is shell → proposition/actions → repository preview or value content → feature/value groups. Preserve these orders at every breakpoint even when columns collapse. File rows target 32px minimum height on desktop and 40px touch height on mobile.

## 5. Primitives and documented states

Every primitive uses semantic HTML, the tokens above, and visible focus. State names are contract names, not suggestions. Unless a primitive is explicitly marked otherwise, implement `default`, `hover`, `focus`, `active`, `disabled`, `loading`, `empty`, and `error` where the state is meaningful.

### Wordmark

- **Structure:** linked brand name plus a project-owned text/SVG mark; no copied external mark.
- **States:** default, hover (ink/signal transition), focus (focus ring), active; disabled/loading/empty/error are not applicable.
- **Responsive:** retain name on desktop; mark-only is allowed below 640px with an accessible name.

### App shell

- **Structure:** `header` with wordmark and navigation, optional utility/status region, then `main` and footer.
- **States:** default, focus on every link/control, loading for route-level content, error for route failure, empty for an empty main region; hover/active/disabled apply to contained controls.
- **Responsive:** one-line desktop header; collapse secondary links before primary navigation; never wrap navigation into two desktop lines.

### Nav item

- **Structure:** text link or button with optional icon and count.
- **States:** default, hover, focus, active route indicator, disabled unavailable route, loading route transition, error route announcement; empty is not applicable.
- **Rules:** active uses signal text or a 2px indicator plus `aria-current`; never color alone.

### Search field

- **Structure:** labeled search input, leading search icon, optional clear button, optional result status.
- **States:** default, hover, focus, active while typing, disabled, loading results, empty results with next step, error with inline explanation.
- **Rules:** label is not placeholder-only; Escape clears or closes; loading uses a shaped result placeholder rather than a spinner-only state.

### Status indicator

- **Structure:** shape/icon plus visible label and optional monospace value.
- **Variants:** healthy, pending, attention, error, unavailable.
- **States:** default, hover/focus only when interactive, active, disabled, loading, empty, error.
- **Rules:** status text remains present when color is unavailable; pending may pulse only when motion is allowed.

### Repository card

- **Structure:** linked repository name, owner/visibility, description, activity metadata, optional language/status marker.
- **States:** default, hover, focus, active/selected, disabled/private-unavailable, loading skeleton, empty collection, error loading card.
- **Rules:** card is a real link when navigable; no invented counts or capabilities; use list rows instead when cards do not communicate elevation.

### Repository tabs

- **Structure:** `nav` of tabs with optional count badges and active indicator.
- **States:** default, hover, focus, active, disabled unavailable feature, loading panel, empty tab content, error panel.
- **Rules:** tabs do not wrap; active tab uses `aria-current` or tab semantics consistently; counts are supplementary text.

### Branch/path control

- **Structure:** branch selector, breadcrumb path, and optional path/search action group.
- **States:** default, hover, focus, active selection, disabled while unavailable, loading tree, empty repository/path, error invalid or unavailable path.
- **Rules:** branch and path values use code typography; breadcrumbs expose the current location and remain keyboard navigable.

### File row

- **Structure:** directory/file icon, name, last commit message, and relative timestamp; optional status badge.
- **States:** default, hover, focus, active/open, disabled inaccessible path, loading skeleton rows, empty directory, error tree row.
- **Rules:** row target is one accessible link where possible; names and paths use mono; commit text truncates only after preserving the name and action.

### Metadata panel

- **Structure:** labeled metrics or key/value facts, with optional language/activity bar and accessible text equivalent.
- **States:** default, hover/focus only for linked metrics, active selected metric, disabled unavailable metric, loading placeholders, empty no metadata, error unavailable metadata.
- **Rules:** desktop may be horizontal; mobile wraps or stacks; visual bars never carry meaning without text.

### README surface

- **Structure:** bounded document surface with headings, prose, code, lists, links, and optional metadata rail.
- **States:** default, hover/focus links, active anchor, disabled unavailable link, loading document skeleton, empty README prompt, error render/read failure.
- **Rules:** prose remains readable at `--layout-reading`; heading order is semantic; code and links are distinguishable without color alone.

### Empty state

- **Structure:** concise title, explanation of what is absent, and one truthful next action or availability note.
- **States:** default, focus/hover/active/disabled on its action, loading while checking, empty is the represented state, error when absence is caused by a failed request.
- **Rules:** no decorative illustration requirement, no fake data, and no unsupported workflow presented as actionable.

## 6. Accessibility and motion

Use landmarks (`header`, `nav`, `main`, `aside`, `footer`), one page `h1`, logical heading order, semantic links/buttons/inputs, and accessible names for icon-only controls. Keyboard order follows visual information order. Focus uses a 2px `--color-signal-1` outline with 4px offset and must remain visible on every surface. Touch targets are at least 40px; contrast targets WCAG AA for all text and controls. Status, selection, file type, and error meaning must have text or icon shape in addition to color. Announce async loading and errors through an appropriate live region without stealing focus.

Motion communicates feedback or state change only. Micro interactions use 100–150ms ease-out; panel/tab transitions use 200–300ms ease-in-out. Animate only `transform` and `opacity`; never animate layout. Loading uses opacity or a static skeleton. Pending status may use a 1.2s opacity pulse; it stops under `prefers-reduced-motion: reduce`. Reduced motion disables non-essential transitions, parallax, looping motion, and route choreography while preserving state changes and focus. No hover motion exists on non-interactive content.

## 7. Accepted debt and evidence

Stage 0 no-forge debt is retired: repository navigation, forge shell, repository browsing hierarchy, file rows, README placement, and the named states are now part of the contract even before all backing workflows exist. Showcase-data debt is accepted temporarily: repository cards, file rows, metadata, and README examples may be typed, clearly identified sample data until real Lore-backed repository APIs are available. Showcase data must never imply that auth, creation, cloning, issues, reviews, mutation, or counts are live; unavailable actions remain visibly disabled with adjacent explanatory copy.

Remaining accepted debt: the current frontend CSS is a Stage 0 implementation baseline and must be migrated toward these named tokens as primitives are built; actual repository data, permissions, and error contracts are not yet available; light theme is intentionally out of scope for the forge milestone; and reference captures describe desktop layouts, so responsive behavior is this contract's explicit SourceLab adaptation rather than a claim about the source sites.

Evidence for this contract is immutable in `.omo/evidence/reference/manifest.json`. Captures are viewport-only, DPR 1, `en-US`, UTC, dark scheme, reduced motion, network-idle, and `document.fonts.ready`; do not recapture them during later QA. No external Forgejo trademark, logo, palette, copy, font, or asset is incorporated into SourceLab.
