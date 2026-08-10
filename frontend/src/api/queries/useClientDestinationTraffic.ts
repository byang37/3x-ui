import { keepPreviousData, useQuery } from '@tanstack/react-query';

import { keys } from '@/api/queryKeys';
import {
  ClientDestinationPageSchema,
  type ClientDestinationPage,
  type DestinationRange,
  type DestinationSort,
  type DestinationSortOrder,
  type DestinationTypeFilter,
} from '@/schemas/client';
import { HttpUtil } from '@/utils';
import { parseMsg } from '@/utils/zodValidate';

export interface ClientDestinationQueryParams {
  range: DestinationRange;
  type: DestinationTypeFilter;
  search: string;
  sort: DestinationSort;
  order: DestinationSortOrder;
  page: number;
  pageSize: number;
}

async function fetchClientDestinationTraffic(
  clientId: number,
  params: ClientDestinationQueryParams,
): Promise<ClientDestinationPage> {
  const query = new URLSearchParams();
  query.set('range', params.range);
  query.set('type', params.type);
  query.set('search', params.search);
  query.set('sort', params.sort);
  query.set('order', params.order);
  query.set('page', String(params.page));
  query.set('pageSize', String(params.pageSize));

  const msg = await HttpUtil.get(
    `/panel/api/clients/${clientId}/destinations?${query.toString()}`,
    undefined,
    { silent: true },
  );
  if (!msg?.success) throw new Error(msg?.msg || 'Failed to fetch client destination traffic');
  const validated = parseMsg(msg, ClientDestinationPageSchema, 'clients/destinations', { strict: true });
  if (!validated.obj) throw new Error('clients/destinations response is empty');
  return validated.obj;
}

export function useClientDestinationTraffic(
  clientId: number,
  params: ClientDestinationQueryParams,
  enabled = true,
) {
  const query = useQuery({
    queryKey: keys.clients.destinationTraffic(clientId, params),
    queryFn: () => fetchClientDestinationTraffic(clientId, params),
    enabled: enabled && clientId > 0,
    placeholderData: keepPreviousData,
  });

  return {
    data: query.data,
    loading: query.isPending && query.fetchStatus === 'fetching',
    fetching: query.isFetching,
    error: query.error ? (query.error as Error).message : '',
    refetch: query.refetch,
  };
}
