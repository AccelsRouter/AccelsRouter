import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { sourceRateModel } from '@/lib/wholesale-ratio'
import { Checkbox } from '@/components/ui/checkbox'
import { SourceTags } from '@/components/distributor-sources'

export function useSourceReview(
  sources: Record<string, string[]> | undefined,
  changes: Record<string, unknown>,
  confirmation?: string
) {
  const { t } = useTranslation()
  const [confirmed, setConfirmed] = useState('')
  const affected = Object.keys(changes).filter(
    (key) => (sources?.[sourceRateModel(key)]?.length ?? 0) > 1
  )
  const mixed = [...new Set(affected.map(sourceRateModel))]
  const signature = JSON.stringify(
    affected.map((key) => [key, sources?.[sourceRateModel(key)], changes[key]])
  )
  const checked = signature === confirmed
  return {
    blocked: mixed.length > 0 && !checked,
    review: mixed.length > 0 && (
      <div className='space-y-2 rounded-md border border-amber-500/50 p-3 text-sm'>
        <strong>{t('Multiple natures')}</strong>
        <ul className='max-h-32 overflow-auto'>
          {mixed.map((name) => (
            <li className='break-all' key={name}>
              {name} · <SourceTags sources={sources?.[name.toLowerCase()]} />
            </li>
          ))}
        </ul>
        <label className='flex items-center gap-2'>
          <Checkbox
            checked={checked}
            onCheckedChange={(value) => setConfirmed(value ? signature : '')}
          />
          {confirmation ??
            t('Apply the shared rate where no nature-specific rate is set')}
        </label>
      </div>
    ),
  }
}
