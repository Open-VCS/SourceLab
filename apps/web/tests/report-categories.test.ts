import { describe, expect, it } from 'vitest';
import { reportCategories } from '$lib/api/repository-reports';
import { reportCategoryLabels } from '$lib/components/ModerationReportForm.svelte';

describe('report categories', () => {
  it('keeps identifiers in the API contract and presentation labels in the form', () => {
    expect(reportCategories).toEqual(['spam', 'abuse', 'malware', 'other']);
    expect(Object.keys(reportCategoryLabels).sort()).toEqual([...reportCategories].sort());
    for (const id of reportCategories) {
      expect(reportCategoryLabels[id].length).toBeGreaterThan(0);
    }
  });
});
