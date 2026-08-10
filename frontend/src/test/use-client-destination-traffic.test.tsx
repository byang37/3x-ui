import type { ReactNode } from 'react';
import { renderHook, waitFor } from '@testing-library/react';
import { QueryClientProvider } from '@tanstack/react-query';
import { afterEach, describe, expect, it, vi } from 'vitest';

import {
  useClientDestinationTraffic,
  type ClientDestinationQueryParams,
} from '@/api/queries/useClientDestinationTraffic';
import { ClientDestinationPageSchema } from '@/schemas/client';
import { makeTestQueryClient } from '@/test/test-utils';
import { HttpUtil, Msg } from '@/utils';

afterEach(() => {
  vi.restoreAllMocks();
});

function wrapperFor() {
  const queryClient = makeTestQueryClient();
  return ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
  );
}

function destinationPage(overrides: Record<string, unknown> = {}) {
  return {
    items: [],
    total: 0,
    page: 1,
    pageSize: 20,
    range: '24h',
    granularities: ['five_minute'],
    approximate: true,
    summary: {
      actualUp: 0,
      actualDown: 0,
      billedUp: 0,
      billedDown: 0,
      attributedActual: 0,
      unknownActual: 0,
      domainConnectionRate: 0,
      domainByteRate: 0,
    },
    collector: {
      configured: true,
      available: true,
      lastError: '',
    },
    ...overrides,
  };
}

const defaultParams: ClientDestinationQueryParams = {
  range: '24h',
  type: 'all',
  search: '',
  sort: 'actual',
  order: 'desc',
  page: 1,
  pageSize: 20,
};

describe('useClientDestinationTraffic', () => {
  it('does not request destination traffic without a client ID', async () => {
    const get = vi.spyOn(HttpUtil, 'get').mockResolvedValue(new Msg(true, '', destinationPage()));

    const { result } = renderHook(
      () => useClientDestinationTraffic(0, defaultParams, true),
      { wrapper: wrapperFor() },
    );

    await waitFor(() => expect(result.current.loading).toBe(false));
    expect(get).not.toHaveBeenCalled();
    expect(result.current.data).toBeUndefined();
  });

  it('encodes every query parameter and normalizes nullable collections', async () => {
    const get = vi.spyOn(HttpUtil, 'get').mockResolvedValue(new Msg(true, '', destinationPage({
      items: null,
      granularities: null,
    })));
    const params: ClientDestinationQueryParams = {
      range: '30d',
      type: 'domain',
      search: 'a b&c.example',
      sort: 'connections',
      order: 'asc',
      page: 3,
      pageSize: 50,
    };

    const { result } = renderHook(
      () => useClientDestinationTraffic(42, params, true),
      { wrapper: wrapperFor() },
    );

    await waitFor(() => expect(result.current.data).toBeDefined());
    const requestUrl = String(get.mock.calls[0]?.[0]);
    expect(requestUrl).toBe('/panel/api/clients/42/destinations?range=30d&type=domain&search=a+b%26c.example&sort=connections&order=asc&page=3&pageSize=50');
    expect(result.current.data?.items).toEqual([]);
    expect(result.current.data?.granularities).toEqual([]);
  });

  it('reports backend and malformed-payload failures', async () => {
    vi.spyOn(HttpUtil, 'get')
      .mockResolvedValueOnce(new Msg(false, 'collector failed', null))
      .mockResolvedValueOnce(new Msg(true, '', destinationPage({ total: 'invalid' })));

    const first = renderHook(
      () => useClientDestinationTraffic(7, defaultParams, true),
      { wrapper: wrapperFor() },
    );
    await waitFor(() => expect(first.result.current.error).toBe('collector failed'));
    first.unmount();

    const second = renderHook(
      () => useClientDestinationTraffic(8, defaultParams, true),
      { wrapper: wrapperFor() },
    );
    await waitFor(() => expect(second.result.current.error).toContain('failed validation'));
  });
});

describe('ClientDestinationPageSchema', () => {
  it('rejects malformed item counters', () => {
    const payload = destinationPage({
      items: [{
        target: 'example.com',
        targetType: 'domain',
        actualUp: '1024',
        actualDown: 0,
        billedUp: 1024,
        billedDown: 0,
        connectionCount: 1,
        lastSeen: 1,
      }],
    });

    expect(ClientDestinationPageSchema.safeParse(payload).success).toBe(false);
  });
});
