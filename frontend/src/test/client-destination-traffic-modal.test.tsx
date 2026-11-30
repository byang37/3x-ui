import { fireEvent, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18next from 'i18next';

import ClientDestinationTrafficModal from '@/pages/clients/ClientDestinationTrafficModal';
import ClientInfoModal from '@/pages/clients/ClientInfoModal';
import { renderWithProviders } from '@/test/test-utils';
import zhCN from '../../../internal/web/translation/zh-CN.json';

const hookState = vi.hoisted(() => ({
  data: undefined as Record<string, unknown> | undefined,
  loading: false,
  fetching: false,
  error: '',
  refetch: vi.fn(),
  calls: [] as Array<[number, Record<string, unknown>, boolean]>,
}));

vi.mock('@/api/queries/useClientDestinationTraffic', () => ({
  useClientDestinationTraffic: (clientId: number, params: Record<string, unknown>, enabled: boolean) => {
    hookState.calls.push([clientId, params, enabled]);
    return {
      data: hookState.data,
      loading: hookState.loading,
      fetching: hookState.fetching,
      error: hookState.error,
      refetch: hookState.refetch,
    };
  },
}));

function page(overrides: Record<string, unknown> = {}) {
  return {
    items: [
      {
        target: 'example.com', targetType: 'domain', actualUp: 1024, actualDown: 2048,
        billedUp: 2048, billedDown: 4096, connectionCount: 3, lastSeen: 1_786_346_400,
      },
      {
        target: '203.0.113.7', targetType: 'ip', actualUp: 256, actualDown: 512,
        billedUp: 512, billedDown: 1024, connectionCount: 1, lastSeen: 1_786_346_300,
      },
      {
        target: '', targetType: 'unknown', actualUp: 32, actualDown: 64,
        billedUp: 32, billedDown: 64, connectionCount: 0, lastSeen: 1_786_346_200,
      },
    ],
    total: 3,
    page: 1,
    pageSize: 20,
    range: '24h',
    granularities: ['five_minute'],
    approximate: true,
    summary: {
      actualUp: 1312,
      actualDown: 2624,
      billedUp: 2592,
      billedDown: 5184,
      attributedActual: 3840,
      unknownActual: 96,
      domainConnectionRate: 0.75,
      domainByteRate: 3072 / 3936,
    },
    collector: { configured: true, available: true, lastError: '' },
    ...overrides,
  };
}

function lastParams() {
  return hookState.calls.at(-1)?.[1];
}

beforeEach(async () => {
  i18next.addResourceBundle('zh-CN', 'translation', zhCN, true, true);
  await i18next.changeLanguage('en-US');
  hookState.data = page();
  hookState.loading = false;
  hookState.fetching = false;
  hookState.error = '';
  hookState.refetch.mockReset();
  hookState.calls = [];
});

afterEach(() => {
  vi.clearAllMocks();
  vi.restoreAllMocks();
});

describe('ClientDestinationTrafficModal', () => {
  it('shows the approved summary, target types, traffic columns and default query', () => {
    renderWithProviders(
      <ClientDestinationTrafficModal open clientId={42} clientEmail="alice" onOpenChange={vi.fn()} />,
    );

    expect(screen.getByRole('dialog', { name: /Client destination traffic details/ })).toBeTruthy();
    expect((document.querySelector('.client-destination-modal') as HTMLElement).style.width).toBe('900px');
    expect(screen.getByText('example.com')).toBeTruthy();
    expect(screen.getByText('203.0.113.7')).toBeTruthy();
    expect(screen.getAllByText('Unknown').length).toBeGreaterThan(0);
    expect(screen.getAllByText('Actual traffic').length).toBeGreaterThan(0);
    expect(screen.getAllByText('Billed traffic').length).toBeGreaterThan(0);
    expect(screen.getByText('75.0%')).toBeTruthy();
    expect(lastParams()).toMatchObject({
      range: '24h', type: 'all', search: '', sort: 'actual', order: 'desc', page: 1,
    });
  });

  it.each([
    ['Destination', 'target'], ['Destination type', 'targetType'],
    ['Upload', 'actualUp'], ['Download', 'actualDown'],
    ['Actual traffic', 'actual'], ['Billed traffic', 'billed'],
    ['Connections', 'connections'], ['Last seen', 'lastSeen'],
  ])('toggles %s on every repeated click', async (label, key) => {
    const matchMedia = window.matchMedia;
    vi.spyOn(window, 'matchMedia').mockImplementation((query) => ({ ...matchMedia(query), matches: true }));
    renderWithProviders(
      <ClientDestinationTrafficModal open clientId={42} clientEmail="alice" onOpenChange={vi.fn()} />,
    );
    const header = screen.getByRole('columnheader', { name: new RegExp('^' + label + '$') });
    for (const direction of key === 'actual' ? ['asc', 'desc', 'asc'] : ['desc', 'asc', 'desc']) {
      fireEvent.click(header);
      await waitFor(() => expect(lastParams()).toMatchObject({ sort: key, order: direction, page: 1 }));
      expect(header.getAttribute('aria-sort')).toBe(direction === 'asc' ? 'ascending' : 'descending');
    }
  });

  it('updates range, submits trimmed search and refreshes', async () => {
    renderWithProviders(
      <ClientDestinationTrafficModal open clientId={42} clientEmail="alice" onOpenChange={vi.fn()} />,
    );

    fireEvent.click(screen.getByText('7 days'));
    await waitFor(() => expect(lastParams()).toMatchObject({ range: '7d', page: 1 }));

    const search = screen.getByPlaceholderText('Search domain or IP');
    fireEvent.change(search, { target: { value: '  example.com  ' } });
    fireEvent.keyDown(search, { key: 'Enter', code: 'Enter' });
    await waitFor(() => expect(lastParams()).toMatchObject({ search: 'example.com', page: 1 }));

    fireEvent.click(screen.getByRole('button', { name: 'Refresh' }));
    expect(hookState.refetch).toHaveBeenCalledTimes(1);
  });

  it('renders unavailable, partial, empty and error guidance', () => {
    hookState.data = page({
      items: [],
      total: 0,
      summary: { ...page().summary as object, attributedActual: 0, unknownActual: 96 },
      collector: { configured: false, available: false, lastError: 'log missing' },
    });
    hookState.error = 'boom';

    renderWithProviders(
      <ClientDestinationTrafficModal open clientId={42} clientEmail="alice" onOpenChange={vi.fn()} />,
    );

    expect(screen.getByText('The Xray access log is not configured or is currently unavailable.')).toBeTruthy();
    expect(screen.getByText('No destination traffic data yet.')).toBeTruthy();
    expect(screen.getByText('Failed to load destination traffic data.')).toBeTruthy();
    expect(screen.getByText(/Domain recognition depends on the Xray sniffing configuration/)).toBeTruthy();
  });

  it('renders representative labels in Simplified Chinese', async () => {
    await i18next.changeLanguage('zh-CN');
    renderWithProviders(
      <ClientDestinationTrafficModal open clientId={42} clientEmail="alice" onOpenChange={vi.fn()} />,
    );

    expect(screen.getByRole('dialog', { name: /客户端访问目标流量详情/ })).toBeTruthy();
    expect(screen.getAllByText('实际流量').length).toBeGreaterThan(0);
    expect(screen.getByPlaceholderText('搜索域名或 IP')).toBeTruthy();
  });
});

describe('ClientInfoModal destination entry', () => {
  it('places the destination row directly after traffic and opens the detail dialog', async () => {
    renderWithProviders(
      <ClientInfoModal
        open
        client={{ id: 42, email: 'alice', enable: true, traffic: { up: 10, down: 20 } }}
        inboundsById={{}}
        isOnline
        onOpenChange={vi.fn()}
      />,
    );

    const trafficLabel = screen.getByText('Traffic');
    const trafficRow = trafficLabel.closest('tr');
    const destinationRow = trafficRow?.nextElementSibling;
    expect(destinationRow?.textContent).toContain('Destination traffic');
    expect(destinationRow?.textContent).toContain('3');
    expect(destinationRow?.textContent).toContain('75.0%');

    fireEvent.click(screen.getByRole('button', { name: /View details/ }));
    await waitFor(() => {
      expect(hookState.calls.some(([, params, enabled]) => params.pageSize === 20 && enabled)).toBe(true);
    });
  });
});
