import type { Page } from './fixture';

// Resolve light-dark() and other CSS expressions the same way Chromium renders
// them, without reading styles from the control being tested.
export function themeToken(
  page: Page,
  property: 'background-color' | 'border-radius' | 'color',
  token: `--${string}`,
): Promise<string> {
  return page.evaluate(({ property, token }) => {
    if (!getComputedStyle(document.documentElement).getPropertyValue(token).trim()) {
      throw new Error(`Missing theme token ${token}`);
    }
    const probe = document.createElement('span');
    probe.hidden = true;
    probe.style.setProperty(property, `var(${token})`, 'important');
    document.body.append(probe);
    try {
      return getComputedStyle(probe).getPropertyValue(property);
    } finally {
      probe.remove();
    }
  }, { property, token });
}
