/// <reference types="vite/client" />
import { render, screen } from '@testing-library/react';
import { FormProvider, useForm } from 'react-hook-form';
import { describe, expect, it } from 'vitest';

import {
  createDefaultMieruClient,
  createDefaultMieruInboundSettings,
} from '@/lib/xray/inbound-defaults';
import { canEnableSniffing, canEnableStream } from '@/lib/xray/protocol-capabilities';
import MieruFields from '@/pages/inbounds/form/protocols/mieru';
import {
  MieruClientSchema,
  MieruInboundSettingsSchema,
  MieruPortBindingSchema,
} from '@/schemas/protocols/inbound/mieru';

function FieldsHarness() {
  const methods = useForm({ defaultValues: { settings: createDefaultMieruInboundSettings() } });
  return (
    <FormProvider {...methods}>
      <MieruFields />
    </FormProvider>
  );
}

describe('Mieru inbound form', () => {
  it('creates one TCP binding and a generated client password', () => {
    const settings = createDefaultMieruInboundSettings();
    expect(settings.portBindings).toEqual([{ port: 443, protocol: 'TCP' }]);
    const client = createDefaultMieruClient({ email: 'alice' });
    expect(client.email).toBe('alice');
    expect(client.password.length).toBeGreaterThan(0);
  });

  it('validates byte-limited credentials and exclusive port choices', () => {
    expect(MieruClientSchema.safeParse({ ...createDefaultMieruClient(), email: 'x'.repeat(64) }).success).toBe(true);
    expect(MieruClientSchema.safeParse({ ...createDefaultMieruClient(), email: '界'.repeat(22) }).success).toBe(false);
    expect(MieruPortBindingSchema.safeParse({ port: 443, protocol: 'TCP' }).success).toBe(true);
    expect(MieruPortBindingSchema.safeParse({ port: 443, portRange: '444-445', protocol: 'TCP' }).success).toBe(false);
    expect(MieruInboundSettingsSchema.safeParse(createDefaultMieruInboundSettings()).success).toBe(true);
  });

  it('does not expose Xray stream or sniffing capabilities', () => {
    expect(canEnableStream({ protocol: 'mieru' })).toBe(false);
    expect(canEnableSniffing({ protocol: 'mieru' })).toBe(false);
  });

  it('renders the binding editor with the default port', () => {
    render(<FieldsHarness />);
    expect(screen.getByDisplayValue('443')).toBeTruthy();
    expect(screen.getByRole('button', { name: /add/i })).toBeTruthy();
  });
});
