import { useTranslation } from 'react-i18next'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import {
  SUPPLIER_MODEL_SOURCE_ALL_OPTIONS as allOptions,
  SUPPLIER_MODEL_SOURCE_OPTIONS as options,
} from '@/features/suppliers/constants'

export function SourceFilter(props: {
  value: string
  change: (value: string) => void
}) {
  const { t } = useTranslation()
  return (
    <NativeSelect
      aria-label={t('Model nature')}
      value={props.value}
      onChange={(e) => props.change(e.target.value)}
      size='sm'
    >
      <NativeSelectOption value='all'>{t('All natures')}</NativeSelectOption>
      <NativeSelectOption value='mixed'>
        {t('Multiple natures')}
      </NativeSelectOption>
      <NativeSelectOption value=''>{t('Not set')}</NativeSelectOption>
      {options.map((o) => (
        <NativeSelectOption key={o.value} value={o.value}>
          {t(o.label)}
        </NativeSelectOption>
      ))}
    </NativeSelect>
  )
}

export function SourceTags(props: { sources?: string[] }) {
  const { t } = useTranslation()
  return (
    <span className='text-muted-foreground text-xs'>
      {(props.sources?.length ? props.sources : [''])
        .map((s) => t(allOptions.find((o) => o.value === s)?.label ?? 'Not set'))
        .join(' / ')}
    </span>
  )
}
