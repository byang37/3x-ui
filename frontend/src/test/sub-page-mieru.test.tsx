import { screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';

import { renderWithProviders } from './test-utils';

describe('subscription page Mieru format', () => {
  it('shows the official JSON download only when the backend provides its URL', async () => {
    window.__SUB_PAGE_DATA__ = {
      sId: 's1',
      enabled: true,
      subMieruUrl: 'https://sub.example.com/mieru/s1',
    } as SubPageData;
    const { default: SubPage } = await import('@/pages/sub/SubPage');

    renderWithProviders(<SubPage />);

    expect(screen.getByText('MIERU JSON')).toBeTruthy();
    const download = screen.getByRole('link', { name: 'Download' });
    expect(download.getAttribute('href')).toBe('https://sub.example.com/mieru/s1?view=raw');
  }, 15_000);
});
