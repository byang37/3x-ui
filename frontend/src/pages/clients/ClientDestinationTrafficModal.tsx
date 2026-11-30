import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  Alert,
  Button,
  Input,
  Modal,
  Segmented,
  Select,
  Space,
  Table,
  Tag,
  Tooltip,
  type TableProps,
} from 'antd';
import { ReloadOutlined } from '@ant-design/icons';

import {
  useClientDestinationTraffic,
  type ClientDestinationQueryParams,
} from '@/api/queries/useClientDestinationTraffic';
import type {
  ClientDestinationItem,
  DestinationRange,
  DestinationSort,
  DestinationSortOrder,
  DestinationTypeFilter,
} from '@/schemas/client';
import { IntlUtil, SizeFormatter } from '@/utils';
import './ClientDestinationTrafficModal.css';

interface ClientDestinationTrafficModalProps {
  open: boolean;
  clientId: number;
  clientEmail: string;
  onOpenChange: (open: boolean) => void;
}

const PAGE_SIZE = 20;

function percent(value: number | null | undefined) {
  return `${(Math.max(0, Math.min(1, value ?? 0)) * 100).toFixed(1)}%`;
}

function targetLabel(item: ClientDestinationItem, unknownLabel: string) {
  if (item.targetType === 'unknown') return <Tag>{unknownLabel}</Tag>;
  if (item.targetType === 'ip') return <Tag color="blue">{item.target}</Tag>;
  return <span className="destination-target">{item.target}</span>;
}

export default function ClientDestinationTrafficModal({
  open,
  clientId,
  clientEmail,
  onOpenChange,
}: ClientDestinationTrafficModalProps) {
  const { t } = useTranslation();
  const [range, setRange] = useState<DestinationRange>('24h');
  const [type, setType] = useState<DestinationTypeFilter>('all');
  const [searchInput, setSearchInput] = useState('');
  const [search, setSearch] = useState('');
  const [sort, setSort] = useState<DestinationSort>('actual');
  const [order, setOrder] = useState<DestinationSortOrder>('desc');
  const [page, setPage] = useState(1);

  const openClientId = open ? clientId : null;
  const [syncedClientId, setSyncedClientId] = useState(openClientId);
  if (openClientId !== syncedClientId) {
    setSyncedClientId(openClientId);
    setRange('24h');
    setType('all');
    setSearchInput('');
    setSearch('');
    setSort('actual');
    setOrder('desc');
    setPage(1);
  }

  const params = useMemo<ClientDestinationQueryParams>(() => ({
    range,
    type,
    search,
    sort,
    order,
    page,
    pageSize: PAGE_SIZE,
  }), [range, type, search, sort, order, page]);
  const { data, loading, fetching, error, refetch } = useClientDestinationTraffic(clientId, params, open);

  const columns = useMemo<TableProps<ClientDestinationItem>['columns']>(() => [
    {
      title: t('pages.clients.destination'),
      dataIndex: 'target',
      key: 'target',
      sortOrder: sort === 'target' ? (order === 'asc' ? 'ascend' : 'descend') : null,
      sorter: true,
      render: (_value, item) => targetLabel(item, t('pages.clients.unknown')),
    },
    {
      title: t('pages.clients.destinationType'),
      dataIndex: 'targetType',
      key: 'targetType',
      sortOrder: sort === 'targetType' ? (order === 'asc' ? 'ascend' : 'descend') : null,
      sorter: true,
      responsive: ['md'],
      render: (value: ClientDestinationItem['targetType']) => t(`pages.clients.${value}`),
    },
    {
      title: t('pages.clients.upload'),
      dataIndex: 'actualUp',
      key: 'actualUp',
      sortOrder: sort === 'actualUp' ? (order === 'asc' ? 'ascend' : 'descend') : null,
      sorter: true,
      responsive: ['md'],
      render: (value: number) => SizeFormatter.sizeFormat(value),
    },
    {
      title: t('pages.clients.download'),
      dataIndex: 'actualDown',
      key: 'actualDown',
      sortOrder: sort === 'actualDown' ? (order === 'asc' ? 'ascend' : 'descend') : null,
      sorter: true,
      responsive: ['md'],
      render: (value: number) => SizeFormatter.sizeFormat(value),
    },
    {
      title: <Tooltip title={t('pages.clients.totalTraffic')}>{t('pages.clients.actualTraffic')}</Tooltip>,
      key: 'actual',
      sorter: true,
      sortOrder: sort === 'actual' ? (order === 'asc' ? 'ascend' : 'descend') : null,
      render: (_value, item) => SizeFormatter.sizeFormat(item.actualUp + item.actualDown),
    },
    {
      title: t('pages.clients.billedTraffic'),
      key: 'billed',
      sorter: true,
      sortOrder: sort === 'billed' ? (order === 'asc' ? 'ascend' : 'descend') : null,
      render: (_value, item) => (
        <Tooltip title={`${t('pages.clients.showTrafficDetails')}: ${t('pages.clients.upload')} ${SizeFormatter.sizeFormat(item.billedUp)} / ${t('pages.clients.download')} ${SizeFormatter.sizeFormat(item.billedDown)}`}>
          <span>{SizeFormatter.sizeFormat(item.billedUp + item.billedDown)}</span>
        </Tooltip>
      ),
    },
    {
      title: t('pages.clients.connections'),
      dataIndex: 'connectionCount',
      key: 'connections',
      sortOrder: sort === 'connections' ? (order === 'asc' ? 'ascend' : 'descend') : null,
      sorter: true,
      responsive: ['sm'],
    },
    {
      title: t('pages.clients.lastSeen'),
      dataIndex: 'lastSeen',
      key: 'lastSeen',
      sortOrder: sort === 'lastSeen' ? (order === 'asc' ? 'ascend' : 'descend') : null,
      sorter: true,
      responsive: ['lg'],
      render: (value: number) => (value > 0 ? IntlUtil.formatDate(value * 1000) : '-'),
    },
  ], [order, sort, t]);

  const handleTableChange: TableProps<ClientDestinationItem>['onChange'] = (pagination, _filters, sorterState, extra) => {
    setPage(extra.action === 'sort' ? 1 : (pagination.current ?? 1));
    const selected = Array.isArray(sorterState) ? sorterState[0] : sorterState;
    if (!selected?.order) return;
    const key = String(selected.columnKey ?? 'actual');
    if (['actual', 'billed', 'connections', 'lastSeen', 'target', 'targetType', 'actualUp', 'actualDown'].includes(key)) {
      setSort(key as DestinationSort);
      setOrder(selected.order === 'ascend' ? 'asc' : 'desc');
    }
  };

  const summary = data?.summary;
  const actualTotal = (summary?.actualUp ?? 0) + (summary?.actualDown ?? 0);
  const billedTotal = (summary?.billedUp ?? 0) + (summary?.billedDown ?? 0);
  const partialAttribution = (summary?.unknownActual ?? 0) > 0;

  return (
    <Modal
      open={open}
      title={<span>{t('pages.clients.destinationDialogLabel')} — {clientEmail}</span>}
      width={900}
      className="client-destination-modal"
      destroyOnHidden
      footer={null}
      onCancel={() => onOpenChange(false)}
    >
      <div className="destination-toolbar">
        <Segmented
          value={range}
          options={[
            { value: '24h', label: t('pages.clients.range24h') },
            { value: '7d', label: t('pages.clients.range7d') },
            { value: '30d', label: t('pages.clients.range30d') },
          ]}
          onChange={(value) => { setRange(value as DestinationRange); setPage(1); }}
        />
        <Select<DestinationTypeFilter>
          value={type}
          className="destination-type-select"
          aria-label={t('pages.clients.destinationType')}
          options={[
            { value: 'all', label: t('pages.clients.allTypes') },
            { value: 'domain', label: t('pages.clients.domain') },
            { value: 'ip', label: t('pages.clients.ip') },
            { value: 'unknown', label: t('pages.clients.unknown') },
          ]}
          onChange={(value) => { setType(value); setPage(1); }}
        />
        <Input.Search
          aria-label={t('pages.clients.searchDestination')}
          value={searchInput}
          maxLength={253}
          allowClear
          className="destination-search"
          placeholder={t('pages.clients.searchDestination')}
          onChange={(event) => setSearchInput(event.target.value)}
          onSearch={(value) => { setSearch(value.trim()); setPage(1); }}
        />
        <Button
          icon={<ReloadOutlined aria-hidden />}
          loading={fetching}
          aria-label={t('pages.clients.refresh')}
          onClick={() => void refetch()}
        >
          {t('pages.clients.refresh')}
        </Button>
      </div>

      <div className="destination-summary">
        <div><span>{t('pages.clients.actualTraffic')}</span><strong>{SizeFormatter.sizeFormat(actualTotal)}</strong></div>
        <div><span>{t('pages.clients.billedTraffic')}</span><strong>{SizeFormatter.sizeFormat(billedTotal)}</strong></div>
        <div><span>{t('pages.clients.attributedTraffic')}</span><strong>{SizeFormatter.sizeFormat(summary?.attributedActual)}</strong></div>
        <div><span>{t('pages.clients.unknownTraffic')}</span><strong>{SizeFormatter.sizeFormat(summary?.unknownActual)}</strong></div>
        <div><span>{t('pages.clients.domainConnectionRate')}</span><strong>{percent(summary?.domainConnectionRate)}</strong></div>
        <div><span>{t('pages.clients.domainByteRate')}</span><strong>{percent(summary?.domainByteRate)}</strong></div>
      </div>

      <Space orientation="vertical" size="small" className="destination-notices">
        {error && (
          <Alert
            type="error"
            showIcon
            title={t('pages.clients.destinationLoadError')}
            description={error}
            action={<Button size="small" onClick={() => void refetch()}>{t('pages.clients.retry')}</Button>}
          />
        )}
        {data && (!data.collector.configured || !data.collector.available) && (
          <Alert type="warning" showIcon title={t('pages.clients.accessLogUnavailable')} description={data.collector.lastError || undefined} />
        )}
        {partialAttribution && <Alert type="info" showIcon title={t('pages.clients.sniffingHint')} />}
        {data?.approximate && <Alert type="info" showIcon title={t('pages.clients.approximateTrafficHint')} />}
      </Space>

      <Table<ClientDestinationItem>
        rowKey={(item) => `${item.targetType}:${item.target}`}
        size="small"
        loading={loading}
        columns={columns}
        sortDirections={['descend', 'ascend', 'descend']}
        dataSource={data?.items ?? []}
        scroll={{ x: 760 }}
        locale={{ emptyText: t('pages.clients.noDestinationData') }}
        pagination={{
          current: page,
          pageSize: data?.pageSize ?? PAGE_SIZE,
          total: data?.total ?? 0,
          showSizeChanger: false,
          hideOnSinglePage: true,
        }}
        onChange={handleTableChange}
      />
    </Modal>
  );
}
