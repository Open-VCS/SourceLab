import { render, screen } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import WorkRow from '../src/lib/dashboard/WorkRow.svelte';

describe('work dashboard rows', () => {
  it('links directly to a work item and labels its repository and status', () => {
    render(WorkRow, {
      props: {
        kind: 'issue',
        href: '/river/versionlab/issues/42',
        title: 'Document the workflow',
        context: 'river/versionlab',
        state: 'open',
      },
    });
    expect(
      screen
        .getByRole('link', { name: 'Document the workflow' })
        .getAttribute('href'),
    ).toBe('/river/versionlab/issues/42');
    expect(screen.getByText('river/versionlab')).toBeTruthy();
    expect(screen.getByText('open')).toBeTruthy();
  });

  it('exposes machine-readable timestamps on activity', () => {
    const { container } = render(WorkRow, {
      props: {
        kind: 'issue_closed',
        href: '/river/versionlab/issues/42',
        title: 'Document the workflow',
        context: 'Closed an issue · river/versionlab',
        occurredAt: '2026-12-03T10:00:00Z',
        timeline: true,
      },
    });
    expect(container.querySelector('time')?.getAttribute('datetime')).toBe(
      '2026-12-03T10:00:00Z',
    );
    expect(screen.getByText('Closed an issue · river/versionlab')).toBeTruthy();
  });
});
