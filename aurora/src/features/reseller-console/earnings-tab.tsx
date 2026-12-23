/*
Earnings tab of the distributor console: the commission on customers that top
up directly. What is still accruing this month, what is closed but held, what
the next payout settles, and what has been paid, with the monthly items,
corrections and payouts behind those figures.
*/
import { useState } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { toIntlLocale } from '@/i18n/languages'
import { Loader2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { formatNumber } from '@/lib/format'
import { Badge } from '@/components/ui/badge'
import { ErrorState } from '@/components/error-state'
import {
  getResellerEarnings,
  listResellerPayouts,
  listResellerSettlementAdjustments,
  listResellerSettlements,
  type ResellerSettlementItem,
} from '@/features/organization-console/api'
import { Td, Th, fmtTime } from '@/features/organization-console/shared'
import {
  acquiringFeeScheduleText,
  payoutMethodLabel,
  settlementAdjustmentLabel,
} from '@/features/reconciliation/finance-api'
import { day, quota } from '@/features/reconciliation/settlement-fields'
import { StatementExport } from './statement-export'
import { StatementPager } from './statement-pager'

function statusBadge(
  status: ResellerSettlementItem['status'],
  t: (key: string) => string
) {
  if (status === 'mixed') return <Badge variant='outline'>{t('Mixed')}</Badge>
  if (status === 'paid') return <Badge variant='secondary'>{t('Paid')}</Badge>
  if (status === 'payable') return <Badge>{t('Payable')}</Badge>
  return <Badge variant='outline'>{t('Held')}</Badge>
}

export function EarningsTab({
  userId,
  orgId,
}: {
  userId: number
  orgId: number
}) {
  const { t } = useTranslation()
  const {
    data: earnings,
    isLoading,
    isError,
    refetch,
  } = useQuery({
    queryKey: ['reseller-earnings', userId, orgId, 'reseller'],
    queryFn: getResellerEarnings,
  })
  if (isError) return <ErrorState onRetry={() => void refetch()} />
  if (isLoading || !earnings) {
    return (
      <div className='flex h-32 items-center justify-center'>
        <Loader2 className='text-muted-foreground h-5 w-5 animate-spin' />
      </div>
    )
  }

  const stats = [
    {
      label: t('Accruing this month'),
      value: earnings.accruing,
      note: t('Not closed yet'),
    },
    {
      label: t('Held'),
      value: earnings.held,
      note: t('Closed; released after the hold'),
    },
    {
      label: t('Due now'),
      value: earnings.due,
      note: t('Settled by the next payout'),
    },
    {
      label: t('Paid out'),
      value: earnings.paid,
      note: t('All payouts so far'),
    },
  ]

  return (
    <div className='flex flex-col gap-4'>
      <h3 className='border-t pt-4 font-semibold'>
        {t('Current settlement status · independent of the date range')}
      </h3>
      <p className='rounded-lg border p-3 text-sm'>
        {t(
          'Only the direct distributor pays the processing fee. No fee is shared upstream.'
        )}
      </p>
      <p className='text-muted-foreground text-sm'>
        {t(
          'You earn commission on customers that top up directly: what they pay for each call, less your wholesale price, less the payment processing fee on each of their top-ups, currently {{fees}}. A month is closed on the 3rd of the next one.',
          { fees: acquiringFeeScheduleText(earnings.acquiring_fees) }
        )}
      </p>
      <div className='border-border/60 grid grid-cols-2 divide-x overflow-hidden rounded-lg border md:grid-cols-4'>
        {stats.map((stat) => (
          <div key={stat.label} className='px-4 py-3'>
            <div className='text-muted-foreground text-xs'>{stat.label}</div>
            <div
              className={`mt-1 text-lg font-bold tabular-nums ${stat.value < 0 ? 'text-destructive' : ''}`}
            >
              {quota(stat.value)}
            </div>
            <div className='text-muted-foreground/70 mt-0.5 text-xs'>
              {stat.note}
            </div>
          </div>
        ))}
      </div>
    </div>
  )
}
export function SettlementTab({
  userId,
  orgId,
}: {
  userId: number
  orgId: number
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const [closedPage, setClosedPage] = useState(1)
  const closed = useQuery({
    queryKey: ['reseller-settlements', userId, orgId, 'reseller', closedPage],
    placeholderData: keepPreviousData,
    queryFn: () => listResellerSettlements(closedPage),
  })
  const [changesPage, setChangesPage] = useState(1)
  const changes = useQuery({
    queryKey: [
      'reseller-settlement-adjustments',
      userId,
      orgId,
      'reseller',
      changesPage,
    ],
    placeholderData: keepPreviousData,
    queryFn: () => listResellerSettlementAdjustments(changesPage),
  })
  const [paymentsPage, setPaymentsPage] = useState(1)
  const payments = useQuery({
    queryKey: ['reseller-payouts', userId, orgId, 'reseller', paymentsPage],
    placeholderData: keepPreviousData,
    queryFn: () => listResellerPayouts(paymentsPage),
  })

  const requests = [closed, changes, payments]
  if (requests.some((q) => q.isError))
    return (
      <ErrorState
        onRetry={() => {
          for (const q of requests) void q.refetch()
        }}
      />
    )
  const items = closed.data?.items,
    adjustments = changes.data?.items,
    payouts = payments.data?.items
  if (requests.some((q) => q.isLoading))
    return <Loader2 className='mx-auto animate-spin' />
  return (
    <div className='flex flex-col gap-4'>
      <div>
        <StatementExport />
      </div>
      {(items ?? []).length === 0 ? (
        <p className='text-muted-foreground py-6 text-center text-sm'>
          {t('No month has been closed yet.')}
        </p>
      ) : (
        <div className='border-border/60 overflow-x-auto rounded-md border'>
          <table className='w-full text-sm'>
            <thead className='bg-muted/40 text-muted-foreground text-xs'>
              <tr>
                <Th>{t('Settlement month')}</Th>
                <Th>{t('Customer')}</Th>
                <Th className='text-right'>{t('Customer price')}</Th>
                <Th className='text-right'>{t('Wholesale price')}</Th>
                <Th className='text-right'>{t('Commission')}</Th>
                <Th>{t('Status')}</Th>
                <Th>{t('Payable from')}</Th>
              </tr>
            </thead>
            <tbody className='divide-border/60 divide-y'>
              {(items ?? []).map((item) => (
                <tr key={item.id}>
                  <Td>{item.period}</Td>
                  <Td>{item.customer_name || t('Unassigned')}</Td>
                  <Td className='text-right tabular-nums'>
                    {quota(item.charged_quota)}
                  </Td>
                  <Td className='text-muted-foreground text-right tabular-nums'>
                    {quota(item.cost_quota)}
                  </Td>
                  <Td className='text-right font-medium tabular-nums'>
                    {quota(item.commission_quota)}
                  </Td>
                  <Td>{statusBadge(item.status, t)}</Td>
                  <Td className='text-muted-foreground'>
                    {item.release_at ? (
                      day(item.release_at)
                    ) : (
                      <div className='space-y-1 text-xs'>
                        <div>
                          {t('Held')} {quota(item.held_quota)}
                        </div>
                        <div>
                          {t('Payable')} {quota(item.payable_quota)}
                        </div>
                        <div>
                          {t('Paid')} {quota(item.paid_quota)}
                        </div>
                      </div>
                    )}
                  </Td>
                </tr>
              ))}
            </tbody>
          </table>
          <StatementPager
            data={closed.data}
            busy={closed.isFetching}
            onPage={setClosedPage}
          />
        </div>
      )}

      {(adjustments ?? []).length > 0 && (
        <div className='border-border/60 overflow-x-auto rounded-md border'>
          <table className='w-full text-sm'>
            <thead className='bg-muted/40 text-muted-foreground text-xs'>
              <tr>
                <Th>{t('Created')}</Th>
                <Th>{t('Adjustment')}</Th>
                <Th>{t('Customer')}</Th>
                <Th className='text-right'>{t('Amount')}</Th>
                <Th>{t('Remark')}</Th>
              </tr>
            </thead>
            <tbody className='divide-border/60 divide-y'>
              {(adjustments ?? []).map((row) => (
                <tr key={row.id}>
                  <Td className='text-muted-foreground'>
                    {fmtTime(row.created_time)}
                  </Td>
                  <Td>{settlementAdjustmentLabel(row.type, row.quota, t)}</Td>
                  <Td>{row.customer_org_id ? row.customer_name : '-'}</Td>
                  <Td
                    className={`text-right tabular-nums ${row.quota < 0 ? 'text-destructive' : ''}`}
                  >
                    {quota(row.quota)}
                  </Td>
                  <Td className='text-muted-foreground'>{row.remark || '-'}</Td>
                </tr>
              ))}
            </tbody>
          </table>
          <StatementPager
            data={changes.data}
            busy={changes.isFetching}
            onPage={setChangesPage}
          />
        </div>
      )}

      {(payouts ?? []).length > 0 && (
        <div className='border-border/60 overflow-x-auto rounded-md border'>
          <table className='w-full text-sm'>
            <thead className='bg-muted/40 text-muted-foreground text-xs'>
              <tr>
                <Th>{t('Paid on')}</Th>
                <Th className='text-right'>{t('Settled')}</Th>
                <Th className='text-right'>{t('Amount sent')}</Th>
                <Th>{t('Method')}</Th>
                <Th>{t('Reference')}</Th>
              </tr>
            </thead>
            <tbody className='divide-border/60 divide-y'>
              {(payouts ?? []).map((payout) => (
                <tr key={payout.id}>
                  <Td className='text-muted-foreground'>
                    {day(payout.paid_time)}
                  </Td>
                  <Td className='text-right tabular-nums'>
                    {quota(payout.quota)}
                  </Td>
                  <Td className='text-right tabular-nums'>
                    {payout.method === 'wallet_debit'
                      ? '-'
                      : `${formatNumber(payout.money, locale)} ${payout.currency}`}
                  </Td>
                  <Td>{payoutMethodLabel(payout.method, t)}</Td>
                  <Td>
                    <span className='font-mono text-[11px]'>
                      {payout.reference || '-'}
                    </span>
                  </Td>
                </tr>
              ))}
            </tbody>
          </table>
          <StatementPager
            data={payments.data}
            busy={payments.isFetching}
            onPage={setPaymentsPage}
          />
        </div>
      )}
    </div>
  )
}
