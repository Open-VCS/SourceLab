# SourceLab web design contract

## 1. Product posture

SourceLab is an operational developer tool. Stage 0 should feel calm, exact, and ready for a terminal-adjacent workflow rather than like a marketing site. The landing page communicates system state first and product direction second.

## 2. Visual references

The foundation uses the neutral operational taste route: Linear-style information density, Stripe-like restraint, and a dark workbench surface without copying either brand. No gradients, decorative illustrations, or novelty effects are required at this stage.

## 3. Tokens

- **Canvas:** `#0b0d10`; raised surface `#11151a`; inset surface `#0f1216`.
- **Ink:** primary `#f0f3f5`; muted `#9aa5ad`; faint `#65717a`.
- **Signal:** cyan `#64d8cb` for healthy states and focus; amber `#e9b872` for attention; red `#f07878` for failure.
- **Lines:** `#242b32` default, `#34414a` emphasized.
- **Type:** system sans stack for UI, `ui-monospace` for labels, endpoint paths, and status values.
- **Spacing:** 4px base unit; page rhythm uses 16, 24, 32, 48, and 80px.
- **Shape:** 10px cards, 6px controls, 1px borders. No shadows; depth comes from surfaces and lines.

## 4. Layout and responsive behavior

The page is a single centered workbench with a 1120px maximum width. A utility rail anchors the brand and environment label. The hero uses a two-column split above 860px, then stacks into one column. Status cards remain readable at 375px without horizontal scrolling.

## 5. Primitives and states

- **Wordmark:** text plus a two-line SVG mark; no emoji or raster icon.
- **Status badge:** dot, label, and monospace value. Healthy, pending, and failed states use signal tokens and text labels, never color alone.
- **Readiness card:** endpoint path, explanatory copy, and current state. Pending is the initial client state; healthy and failed are real response states.
- **Action link:** underlined text link with visible keyboard focus; no decorative hover motion.

## 6. Accessibility and motion

The document has one `h1`, a logical heading order, visible focus rings, semantic landmarks, and status text that is not color-dependent. Motion is limited to a 1.2s opacity pulse on the pending status dot to communicate an in-flight request; it respects `prefers-reduced-motion`.

## 7. Accepted Stage 0 debt

The page intentionally has no repository navigation, auth, or forge UI. It is a readiness surface until the backend contracts and repository workflows are implemented.
