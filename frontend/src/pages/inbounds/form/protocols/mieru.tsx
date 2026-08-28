import { MinusOutlined, PlusOutlined } from '@ant-design/icons';
import { Button, Collapse, Form, Input, InputNumber, Select, Space, Switch } from 'antd';
import { useFieldArray, useFormContext, useWatch } from 'react-hook-form';
import { useTranslation } from 'react-i18next';

import { FormField } from '@/components/form/rhf';
import { InputAddon } from '@/components/ui';

function BindingRow({ index, removable, remove }: { index: number; removable: boolean; remove: () => void }) {
  const { control, setValue } = useFormContext();
  const { t } = useTranslation();
  const range = useWatch({ control, name: `settings.portBindings.${index}.portRange` }) as string | undefined;
  const useRange = range != null;
  return (
    <Space.Compact block className="mb-8">
      <InputAddon>{String(index + 1)}</InputAddon>
      <FormField name={['settings', 'portBindings', index, 'protocol']} noStyle>
        <Select style={{ width: 100 }} options={[{ value: 'TCP', label: 'TCP' }, { value: 'UDP', label: 'UDP' }]} />
      </FormField>
      <Select
        aria-label={t('pages.inbounds.form.mieruPortMode')}
        value={useRange ? 'range' : 'port'}
        style={{ width: 110 }}
        options={[
          { value: 'port', label: t('pages.inbounds.port') },
          { value: 'range', label: t('pages.inbounds.form.mieruPortRange') },
        ]}
        onChange={(mode) => {
          if (mode === 'range') {
            setValue(`settings.portBindings.${index}.port`, undefined);
            setValue(`settings.portBindings.${index}.portRange`, '20000-20010');
          } else {
            setValue(`settings.portBindings.${index}.portRange`, undefined);
            setValue(`settings.portBindings.${index}.port`, 443);
          }
        }}
      />
      {useRange ? (
        <FormField name={['settings', 'portBindings', index, 'portRange']} noStyle>
          <Input placeholder="20000-20010" />
        </FormField>
      ) : (
        <FormField name={['settings', 'portBindings', index, 'port']} noStyle>
          <InputNumber min={1} max={65535} style={{ width: '100%' }} />
        </FormField>
      )}
      <Button aria-label={t('remove')} disabled={!removable} onClick={remove}>
        <MinusOutlined />
      </Button>
    </Space.Compact>
  );
}

export default function MieruFields() {
  const { control } = useFormContext();
  const { t } = useTranslation();
  const { fields, append, remove } = useFieldArray({ control, name: 'settings.portBindings' });
  return (
    <>
      <Form.Item label={t('pages.inbounds.form.mieruPortBindings')}>
        <Button size="small" onClick={() => append({ port: 443, protocol: 'TCP' })}>
          <PlusOutlined /> {t('add')}
        </Button>
      </Form.Item>
      <Form.Item wrapperCol={{ span: 24 }}>
        {fields.map((field, index) => (
          <BindingRow key={field.id} index={index} removable={fields.length > 1} remove={() => remove(index)} />
        ))}
      </Form.Item>
      <Collapse
        ghost
        items={[{
          key: 'advanced',
          label: t('pages.xray.advancedTemplate'),
          children: (
            <>
              <FormField name={['settings', 'mtu']} label={t('pages.inbounds.form.mieruMtu')}>
                <InputNumber min={1280} max={1500} style={{ width: '100%' }} />
              </FormField>
              <FormField name={['settings', 'userHintIsMandatory']} label={t('pages.inbounds.form.mieruUserHintMandatory')} valueProp="checked">
                <Switch />
              </FormField>
              <FormField name={['settings', 'trafficPattern']} label={t('pages.inbounds.form.mieruTrafficPattern')}>
                <Input.TextArea autoSize={{ minRows: 2 }} />
              </FormField>
            </>
          ),
        }]}
      />
    </>
  );
}
