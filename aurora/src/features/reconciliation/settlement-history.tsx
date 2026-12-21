/*
What the platform owes each distributor for its direct top-up customers, and
the work finance does on it: close a month, record a payout already made,
correct an amount, or take a debt out of the distributor's wallet.
*/
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { formatNumber } from '@/lib/format'
import { Badge } from '@/components/ui/badge'
import {
  listPayouts,
  listSettlementAdjustments,
  listSettlementItems,
  payoutMethodLabel,
  settlementAdjustmentLabel,
} from './finance-api'
import { cell, day, quota, right, statusBadge } from './settlement-fields'

export function SettlementItems(props: { period: string }) {
  const { t } = useTranslation()
  const { data } = useQuery({
    queryKey: ['admin-settlement-items', props.period],
    queryFn: () =>
      listSettlementItems({
        page: 1,
        pageSize: 100,
        period: props.period || undefined,
      }),
    placeholderData: keepPreviousData,
  })
  const items = data?.items ?? []
  if (items.length === 0) return null
  return (
    <div className='border-border/60 max-h-[360px] overflow-auto rounded-md border'>
      <table className='w-full text-sm'>
        <thead className='bg-muted/40 text-muted-foreground sticky top-0 text-xs'>
          <tr>
            <th className={`${cell} text-left font-medium`}>
              {t('Settlement month')}
            </th>
            <th className={`${cell} text-left font-medium`}>
              {t('Distributor')}
            </th>
            <th className={`${cell} text-left font-medium`}>{t('Customer')}</th>
            <th className={`${right} font-medium`}>{t('Customer price')}</th>
            <th className={`${right} font-medium`}>{t('Wholesale price')}</th>
            <th className={`${right} font-medium`}>{t('Commission')}</th>
            <th className={`${cell} text-left font-medium`}>{t('Status')}</th>
            <th className={`${cell} text-left font-medium`}>
              {t('Payable from')}
            </th>
          </tr>
        </thead>
        <tbody className='divide-border/60 divide-y'>
          {items.map((item) => (
            <tr key={item.id}>
              <td className={cell}>{item.period}</td>
              <td className={cell}>{item.reseller_name}</td>
              <td className={cell}>{item.customer_name}</td>
              <td className={right}>{quota(item.charged_quota)}</td>
              <td className={`${right} text-muted-foreground`}>
                {quota(item.cost_quota)}
              </td>
              <td className={`${right} font-medium`}>
                {quota(item.commission_quota)}
              </td>
              <td className={cell}>{statusBadge(item.status, t)}</td>
              <td className={`${cell} text-muted-foreground`}>
                {day(item.release_at)}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

// What moved a distributor's account outside the monthly items, newest first:
// processing fees, reversed payments, late usage and corrections.
export function Adjustments() {
  const { t } = useTranslation()
  const { data } = useQuery({
    queryKey: ['admin-settlement-adjustments'],
    queryFn: () => listSettlementAdjustments({ page: 1, pageSize: 50 }),
  })
  const rows = data?.items ?? []
  if (rows.length === 0) return null
  return (
    <div className='border-border/60 max-h-[300px] overflow-auto rounded-md border'>
      <table className='w-full text-sm'>
        <thead className='bg-muted/40 text-muted-foreground sticky top-0 text-xs'>
          <tr>
            <th className={`${cell} text-left font-medium`}>{t('Created')}</th>
            <th className={`${cell} text-left font-medium`}>
              {t('Distributor')}
            </th>
            <th className={`${cell} text-left font-medium`}>
              {t('Adjustment')}
            </th>
            <th className={`${cell} text-left font-medium`}>{t('Customer')}</th>
            <th className={`${right} font-medium`}>{t('Amount')}</th>
            <th className={`${cell} text-left font-medium`}>{t('Remark')}</th>
            <th className={`${cell} text-left font-medium`}>{t('Status')}</th>
          </tr>
        </thead>
        <tbody className='divide-border/60 divide-y'>
          {rows.map((row) => (
            <tr key={row.id}>
              <td className={`${cell} text-muted-foreground`}>
                {day(row.created_time)}
              </td>
              <td className={cell}>{row.reseller_name}</td>
              <td className={cell}>
                {settlementAdjustmentLabel(row.type, row.quota, t)}
              </td>
              <td className={cell}>
                {row.customer_org_id ? row.customer_name : '-'}
              </td>
              <td
                className={`${right} ${row.quota < 0 ? 'text-destructive' : ''}`}
              >
                {quota(row.quota)}
              </td>
              <td className={`${cell} text-muted-foreground`}>
                {row.remark || '-'}
              </td>
              <td className={cell}>
                {row.payout_id ? (
                  <Badge variant='secondary'>{t('Already settled')}</Badge>
                ) : (
                  <Badge variant='outline'>{t('Not settled')}</Badge>
                )}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

export function Payouts() {
  const { t } = useTranslation()
  const { data } = useQuery({
    queryKey: ['admin-reseller-payouts'],
    queryFn: () => listPayouts({ page: 1, pageSize: 50 }),
  })
  const payouts = data?.items ?? []
  if (payouts.length === 0) return null
  return (
    <div className='border-border/60 max-h-[300px] overflow-auto rounded-md border'>
      <table className='w-full text-sm'>
        <thead className='bg-muted/40 text-muted-foreground sticky top-0 text-xs'>
          <tr>
            <th className={`${cell} text-left font-medium`}>{t('Paid on')}</th>
            <th className={`${cell} text-left font-medium`}>
              {t('Distributor')}
            </th>
            <th className={`${right} font-medium`}>{t('Settled')}</th>
            <th className={`${right} font-medium`}>{t('Amount sent')}</th>
            <th className={`${cell} text-left font-medium`}>{t('Method')}</th>
            <th className={`${cell} text-left font-medium`}>
              {t('Reference')}
            </th>
            <th className={`${cell} text-left font-medium`}>
              {t('Invoice no.')}
            </th>
          </tr>
        </thead>
        <tbody className='divide-border/60 divide-y'>
          {payouts.map((payout) => (
            <tr key={payout.id}>
              <td className={`${cell} text-muted-foreground`}>
                {day(payout.paid_time)}
              </td>
              <td className={cell}>{payout.reseller_name}</td>
              <td className={right}>{quota(payout.quota)}</td>
              <td className={right}>
                {payout.method === 'wallet_debit'
                  ? '-'
                  : `${formatNumber(payout.money)} ${payout.currency}`}
              </td>
              <td className={cell}>{payoutMethodLabel(payout.method, t)}</td>
              <td className={`${cell} font-mono text-[11px]`}>
                {payout.reference || '-'}
              </td>
              <td className={`${cell} font-mono text-[11px]`}>
                {payout.invoice_no || '-'}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}
