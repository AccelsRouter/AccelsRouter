import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Network } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { formatQuotaWithCurrency } from '@/lib/currency'
import { formatNumber, formatTimestamp } from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import {
  cancelDistributorOffer,
  listSubResellers,
} from '@/features/organization-console/api'
import { MONEY_OPTS } from '@/features/organization-console/shared'
import { GrantCreditDialog, InviteDistributorDialog } from './network-dialogs'

export function DistributorNetwork(props: { id: number }) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const list = useQuery({
    queryKey: ['sub-resellers', props.id],
    queryFn: listSubResellers,
  })
  const cancel = useMutation({
    mutationFn: cancelDistributorOffer,
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: ['sub-resellers', props.id] })
    },
    onError: (e) => handleServerError(e),
  })
  const rows = list.data?.children ?? []
  const sales = rows.reduce((n, row) => n + row.sales, 0)
  const cost = rows.reduce((n, row) => n + row.cost, 0)
  const money = (value: number) => formatQuotaWithCurrency(value, MONEY_OPTS)

  if (list.isLoading) return <LoadingState />
  if (list.isError) return <ErrorState onRetry={() => void list.refetch()} />
  return (
    <div className='space-y-5'>
      <div className='flex flex-wrap items-center justify-between gap-3'>
        <div>
          <h2 className='font-semibold'>{t('Tier 2 distributors')}</h2>
          <p className='text-muted-foreground text-sm'>
            {t(
              'Credit limits are consumed per request. Your wallet pays at your cost price.'
            )}
          </p>
        </div>
        <InviteDistributorDialog id={props.id} />
      </div>
      {list.data?.pending.map((offer) => (
        <div
          key={offer.id}
          className='flex flex-wrap items-center gap-3 rounded-xl border border-dashed p-4'
        >
          <Badge variant='secondary'>{t('Pending')}</Badge>
          <div className='flex-1'>
            <p className='font-medium'>
              {offer.name} · {formatNumber(offer.percent)}%
            </p>
            <p className='text-muted-foreground text-sm'>
              {t('User ID')} #{offer.user_id} · {t('Expires at')}{' '}
              {formatTimestamp(offer.expires_at)}
            </p>
          </div>
          <Button
            variant='outline'
            disabled={cancel.isPending}
            onClick={() => cancel.mutate(offer.id)}
          >
            {t('Revoke invitation')}
          </Button>
        </div>
      ))}
      {rows.length === 0 ? (
        <EmptyState
          icon={Network}
          bordered
          title={t('No tier 2 distributors yet')}
          description={t(
            'Eligible users can accept in Organization within 7 days.'
          )}
        />
      ) : (
        <>
          <dl className='grid gap-3 sm:grid-cols-3'>
            {[
              [t('Wholesale sales'), money(sales)],
              [t('Cost'), money(cost)],
              [t('Gross margin'), money(sales - cost)],
            ].map(([label, value]) => (
              <div key={label} className='bg-muted/40 rounded-xl border p-4'>
                <dt className='text-muted-foreground text-sm'>{label}</dt>
                <dd className='mt-1 text-xl font-semibold tabular-nums'>
                  {value}
                </dd>
              </div>
            ))}
          </dl>
          <div className='divide-y rounded-xl border'>
            {rows.map((r) => (
              <div className='flex flex-wrap items-center gap-4 p-4' key={r.id}>
                <div className='min-w-44 flex-1'>
                  <span className='font-semibold'>{r.name}</span>{' '}
                  <Badge variant='outline'>
                    {r.status === 'active' ? t('Active') : t('Suspended')}
                  </Badge>
                  <div className='text-muted-foreground mt-1 text-xs'>
                    #{r.id} · {t('Purchase rate')}{' '}
                    {formatNumber((r.rates['*'] ?? 1) * 100)}%
                  </div>
                </div>
                <dl className='grid grow grid-cols-2 gap-3 text-sm tabular-nums'>
                  <div>
                    <dt className='text-muted-foreground'>
                      {t('Available credit')}
                    </dt>
                    <dd>{money(r.wallet_quota)}</dd>
                  </div>
                  <div>
                    <dt className='text-muted-foreground'>
                      {t('Gross margin')}
                    </dt>
                    <dd>{money(r.sales - r.cost)}</dd>
                  </div>
                </dl>
                <GrantCreditDialog id={props.id} child={r} />
              </div>
            ))}
          </div>
        </>
      )}
    </div>
  )
}
