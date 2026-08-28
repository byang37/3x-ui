import { z } from 'zod';

const credential = z.string().refine(
  (value) => {
    const bytes = new TextEncoder().encode(value).length;
    return bytes >= 1 && bytes <= 64;
  },
  'pages.inbounds.form.mieruCredentialLength',
);

export const MieruClientSchema = z.object({
  email: credential,
  password: credential,
  limitIp: z.number().int().min(0).default(0),
  totalGB: z.number().int().min(0).default(0),
  expiryTime: z.number().int().default(0),
  enable: z.boolean().default(true),
  tgId: z.union([z.number(), z.string()]).transform((value) => Number(value) || 0).default(0),
  subId: z.string().default(''),
  comment: z.string().default(''),
  reset: z.number().int().min(0).default(0),
  created_at: z.number().int().optional(),
  updated_at: z.number().int().optional(),
});
export type MieruClient = z.infer<typeof MieruClientSchema>;

export const MieruTransportSchema = z.enum(['TCP', 'UDP']);
export type MieruTransport = z.infer<typeof MieruTransportSchema>;

const validRange = (value: string) => {
  const match = /^(\d+)-(\d+)$/.exec(value);
  if (!match) return false;
  const start = Number(match[1]);
  const end = Number(match[2]);
  return start >= 1 && end <= 65535 && start <= end;
};

export const MieruPortBindingSchema = z.object({
  port: z.number().int().min(1).max(65535).optional(),
  portRange: z.string().refine(validRange, 'pages.inbounds.form.mieruPortRangeInvalid').optional(),
  protocol: MieruTransportSchema,
}).refine(
  (binding) => (binding.port == null) !== (binding.portRange == null),
  'pages.inbounds.form.mieruPortChoice',
);
export type MieruPortBinding = z.infer<typeof MieruPortBindingSchema>;

export const MieruInboundSettingsSchema = z.object({
  clients: z.array(MieruClientSchema).default([]),
  portBindings: z.array(MieruPortBindingSchema).min(1),
  mtu: z.number().int().min(1280).max(1500).optional(),
  trafficPattern: z.string().optional(),
  userHintIsMandatory: z.boolean().default(false),
});
export type MieruInboundSettings = z.infer<typeof MieruInboundSettingsSchema>;
