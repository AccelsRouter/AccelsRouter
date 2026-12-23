/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
/*
Admin "Organizations" page — table of enterprise/reseller organizations
with create, edit, invoiced credit (top-up), and a per-org ledger dialog.

Backend: /api/admin/organizations (see controller/organization_admin.go).
*/
import { useTranslation } from 'react-i18next'
import { formatPercent } from '@/lib/format'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { parseModelsField } from './organization-format'
import type { Organization } from './types'

export function ResellerModelsSummaryCell(props: {
  org: Organization
  onOpenDetail: () => void
}) {
  const { t } = useTranslation()
  const org = props.org
  const allowed = parseModelsField(org.allowed_models)
  const ratios = org.wholesale_ratios ?? {}
  const ratioValues = Object.entries(ratios)
    .filter(([m]) => m !== '*')
    .map(([, rate]) => rate)
  const boundChannels = org.bound_channel_names ?? []
  const pricedModels = new Set<string>()
  for (const raw of Object.keys(ratios)) {
    const key = raw.trim().toLowerCase()
    if (key === '*') continue
    if (key.startsWith('=~source/')) {
      const separator = key.indexOf('/', '=~source/'.length)
      if (separator !== -1 && separator + 1 < key.length) {
        pricedModels.add(key.slice(separator + 1))
      }
    } else if (key) {
      pricedModels.add(key.startsWith('=') ? key.slice(1) : key)
    }
  }
  const totalModels = new Set([
    ...allowed.map((name) => name.trim().toLowerCase()),
    ...pricedModels,
  ]).size

  if (org.parent_reseller_id) {
    let mode = t('Custom')
    if (org.model_scope === 'none') mode = t('All models disabled')
    else if (org.model_scope === 'quoted')
      mode = t('Priced individually by primary distributor')
    else if (!allowed.length) mode = t('Inherited')
    else if (!org.model_scope) mode = t('Review inheritance')
    return (
      <button
        type='button'
        className='text-left text-xs'
        onClick={props.onOpenDetail}
      >
        <span className='font-medium'>{mode}</span>
        <div className='text-muted-foreground'>
          {boundChannels.length
            ? boundChannels.join(', ')
            : t('Inherited routing')}
        </div>
        {org.parent_paused && (
          <Badge variant='secondary'>{t('Paused by parent')}</Badge>
        )}
      </button>
    )
  }
  let rangeText = ''
  if (ratioValues.length > 0) {
    const min = Math.min(...ratioValues)
    const max = Math.max(...ratioValues)
    rangeText =
      min === max
        ? formatPercent(min * 100)
        : `${formatPercent(min * 100)}–${formatPercent(max * 100)}`
  }

  if (allowed.length === 0 && boundChannels.length > 0) {
    const visible = boundChannels.slice(0, 2)
    const rest = boundChannels.length - visible.length
    return (
      <button
        type='button'
        onClick={props.onOpenDetail}
        title={boundChannels.join(', ')}
        className='bg-muted/50 hover:bg-muted inline-flex max-w-[240px] flex-wrap items-center gap-1 rounded-md border px-2 py-1 text-left text-xs transition-colors'
      >
        {visible.map((ch) => (
          <Badge
            key={ch}
            variant='secondary'
            className='max-w-[140px] truncate px-1.5 py-0 text-[11px] font-normal'
          >
            {ch}
          </Badge>
        ))}
        {rest > 0 && (
          <span className='text-muted-foreground text-[11px] tabular-nums'>
            +{rest}
          </span>
        )}
        {rangeText && (
          <span className='rounded bg-amber-500/15 px-1.5 py-0.5 text-[11px] font-semibold text-amber-600 tabular-nums dark:text-amber-400'>
            {rangeText}
          </span>
        )}
      </button>
    )
  }

  if (totalModels === 0) {
    return (
      <Button
        type='button'
        variant='ghost'
        size='xs'
        onClick={props.onOpenDetail}
        className='text-muted-foreground h-6 px-1.5 text-xs'
      >
        {t('All models')}
      </Button>
    )
  }

  return (
    <button
      type='button'
      onClick={props.onOpenDetail}
      className='bg-muted/50 hover:bg-muted inline-flex max-w-[240px] items-center gap-1.5 rounded-md border px-2 py-1 text-left text-xs transition-colors'
    >
      <span className='font-medium tabular-nums'>
        {t('{{count}} models', { count: totalModels })}
      </span>
      {rangeText && (
        <span className='rounded bg-amber-500/15 px-1.5 py-0.5 text-[11px] font-semibold text-amber-600 tabular-nums dark:text-amber-400'>
          {rangeText}
        </span>
      )}
    </button>
  )
}
