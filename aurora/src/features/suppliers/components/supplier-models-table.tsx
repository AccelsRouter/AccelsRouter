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
import { Link } from '@tanstack/react-router'
import { toIntlLocale } from '@/i18n/languages'
import { Download, Pencil } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { formatNumber } from '@/lib/format'
import { Button } from '@/components/ui/button'
import { StaticDataTable } from '@/components/data-table'
import { StatusBadge } from '@/components/status-badge'
import {
  SUPPLIER_MODEL_SOURCE_ALL_OPTIONS,
  SUPPLIER_MODEL_SOURCE_VARIANTS,
  optionLabel,
} from '../constants'
import { exportSupplierModelsCsv } from '../lib/export'
import type { SupplierChannelView, SupplierModel } from '../types'

export function SupplierModelsTable(props: {
  models: SupplierModel[]
  channels?: SupplierChannelView[]
  supplierCode?: string
  supplierName?: string
  /** Offers a per-row edit; needs the write permission. */
  onEdit?: (row: SupplierModel) => void
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  return (
    <div className='flex flex-col gap-3'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <p className='text-muted-foreground text-sm'>
          {t('{{count}} model rows', { count: props.models.length })}
        </p>
        <Button
          variant='outline'
          size='sm'
          disabled={props.models.length === 0}
          onClick={() =>
            exportSupplierModelsCsv({
              models: props.models,
              channels: props.channels ?? [],
              supplierCode: props.supplierCode ?? '',
              supplierName: props.supplierName ?? '',
              t,
            })
          }
        >
          <Download aria-hidden='true' />
          {t('Export CSV')}
        </Button>
      </div>
      <StaticDataTable
        columns={[
          {
            id: 'model_name',
            header: t('Model name'),
            cell: (row: SupplierModel) => (
              <span className='font-mono text-xs'>{row.model_name || '—'}</span>
            ),
          },
          {
            id: 'variant',
            header: t('Variant'),
            cell: (row: SupplierModel) => row.variant || '—',
          },
          {
            id: 'source',
            header: t('Nature'),
            cell: (row: SupplierModel) => {
              const label = optionLabel(
                SUPPLIER_MODEL_SOURCE_ALL_OPTIONS,
                row.source
              )
              return label ? (
                <StatusBadge
                  label={t(label)}
                  variant={SUPPLIER_MODEL_SOURCE_VARIANTS[row.source]}
                  copyable={false}
                />
              ) : (
                '—'
              )
            },
          },
          {
            id: 'available_quantity',
            header: t('Available quantity'),
            cell: (row: SupplierModel) =>
              row.available_quantity === null ||
              row.available_quantity === undefined
                ? '—'
                : formatNumber(row.available_quantity, locale),
          },
          {
            id: 'channel',
            header: t('Channel'),
            cell: (row: SupplierModel) => {
              if (!row.channel_id) return '—'
              const channel = props.channels?.find(
                (c) => c.channel_id === row.channel_id
              )
              return channel?.name
                ? `#${row.channel_id} ${channel.name}`
                : `#${row.channel_id}`
            },
          },
          {
            id: 'discount_pct',
            header: t('Discount (% of list price)'),
            cell: (row: SupplierModel) =>
              row.discount_pct === null
                ? '—'
                : `${formatNumber(row.discount_pct, locale)}%`,
          },
          {
            id: 'concurrency',
            header: t('Concurrency'),
            cell: (row: SupplierModel) => formatNumber(row.concurrency, locale),
          },
          {
            id: 'tested',
            header: t('Tested'),
            cell: (row: SupplierModel) => (
              <StatusBadge
                label={row.tested ? t('Tested') : t('Not tested')}
                variant={row.tested ? 'success' : 'neutral'}
                copyable={false}
              />
            ),
          },
          {
            id: 'enabled',
            header: t('Enabled'),
            cell: (row: SupplierModel) => (row.enabled ? t('Yes') : t('No')),
          },
          {
            id: 'remark',
            header: t('Remarks'),
            cell: (row: SupplierModel) => row.remark || '—',
          },
          {
            id: 'actions',
            header: <span className='sr-only'>{t('Actions')}</span>,
            cell: (row: SupplierModel) => (
              <div className='flex flex-wrap items-center gap-3'>
                {props.onEdit && row.id ? (
                  <Button
                    variant='ghost'
                    size='sm'
                    onClick={() => props.onEdit?.(row)}
                    aria-label={t('Edit model {{name}}', {
                      name: row.model_name,
                    })}
                  >
                    <Pencil aria-hidden='true' />
                    {t('Edit')}
                  </Button>
                ) : null}
                {row.model_name ? (
                  <Link
                    to='/suppliers/models'
                    search={{ model: row.model_name }}
                    className='text-primary text-sm hover:underline'
                  >
                    {t('Compare prices')}
                  </Link>
                ) : null}
              </div>
            ),
          },
        ]}
        data={props.models}
        getRowKey={(row, index) => row.id ?? index}
        emptyContent={t('No models yet')}
      />
    </div>
  )
}
