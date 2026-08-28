import { describe, expect, it } from 'vitest';

import { genInboundLinks } from '@/lib/xray/inbound-link';
import { parseLinkParts } from '@/lib/xray/link-label';
import { isInboundMultiUser } from '@/pages/inbounds/list/helpers';
import { InboundSchema } from '@/schemas/api/inbound';

const TRAFFIC_PATTERN = 'CCoQARoECAEQCiIYCAMQASoIMDAwMTAyMDMqCDA0MDUwNjA3';

function mieruInbound() {
  return InboundSchema.parse({
    id: 91,
    remark: 'CM entry',
    listen: '0.0.0.0',
    port: 443,
    protocol: 'mieru',
    settings: {
      clients: [
        { email: 'alice@example.com', password: 'p@ss:word', enable: true },
        { email: 'bob', password: 'second-password', enable: true },
      ],
      portBindings: [
        { port: 443, protocol: 'TCP' },
        { portRange: '20000-20002', protocol: 'UDP' },
      ],
      mtu: 1400,
      trafficPattern: TRAFFIC_PATTERN,
      userHintIsMandatory: true,
    },
  });
}

describe('Mieru client links', () => {
  it('emits one upstream-compatible link per client with paired bindings', () => {
    const inbound = mieruInbound();
    const output = genInboundLinks({
      inbound,
      remark: 'CM entry',
      fallbackHostname: 'jp.example.test',
    });
    const links = output.split('\r\n').filter(Boolean);

    expect(links).toHaveLength(2);
    const first = new URL(links[0]);
    expect(first.protocol).toBe('mierus:');
    expect(decodeURIComponent(first.username)).toBe('alice@example.com');
    expect(decodeURIComponent(first.password)).toBe('p@ss:word');
    expect(first.hostname).toBe('jp.example.test');
    expect(first.searchParams.getAll('port')).toEqual(['443', '20000-20002']);
    expect(first.searchParams.getAll('protocol')).toEqual(['TCP', 'UDP']);
    expect(first.searchParams.get('mtu')).toBe('1400');
    expect(first.searchParams.get('profile')).toBe('CM entry');
    expect(first.searchParams.get('traffic-pattern')).toBe(TRAFFIC_PATTERN);

    expect(decodeURIComponent(new URL(links[1]).username)).toBe('bob');
  });

  it('labels Mieru links and treats the inbound as multi-user', () => {
    const inbound = mieruInbound();
    const link = genInboundLinks({
      inbound,
      remark: 'CM entry',
      fallbackHostname: 'jp.example.test',
    }).split('\r\n')[0];

    expect(parseLinkParts(link)).toMatchObject({
      protocol: 'Mieru',
      network: 'TCP,UDP',
      remark: 'CM entry',
      port: '443,20000-20002',
    });
    expect(isInboundMultiUser(inbound)).toBe(true);
  });
});
