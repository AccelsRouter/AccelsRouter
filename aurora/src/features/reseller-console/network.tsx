import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { toIntlLocale } from '@/i18n/languages'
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
import { DistributorActions } from './distributor-actions'
import { ManagementRequest } from './management-request'
import { GrantCreditDialog, InviteDistributorDialog } from './network-dialogs'

export function DistributorNetwork(props: { id: number }) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const client = useQueryClient()
  const list = useQuery({
    queryKey: ['sub-resellers', props.id],
    queryFn: listSubResellers,
    refetchInterval: (query) => query.state.data?.management_request?.status === 'pending' ? 30_000 : false,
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
  const unused = rows.reduce((s, row) => s + Math.max(0, row.wallet_quota), 0)
  const cost = rows.reduce((n, row) => n + row.cost, 0)
  const money = (value: number) => formatQuotaWithCurrency(value, MONEY_OPTS)

  if (list.isLoading) return <LoadingState />
  if (list.isError) return <ErrorState onRetry={() => void list.refetch()} />
  return (
    <div className='space-y-5'>
      <div className='flex flex-wrap items-center justify-between gap-3'>
        <div>
          <h2 className='font-semibold'>{t('Distributor management')}</h2>
          <p className='text-muted-foreground text-sm'>
            {t(
              'Credit limits are consumed per request. Your wallet pays at your cost price.'
            )}
          </p>
        </div>
        {list.data && !list.data.manage_children ? (
          <ManagementRequest orgId={props.id} request={list.data.management_request} />
        ) : (
          <InviteDistributorDialog id={props.id} data={list.data} />
        )}
      </div>
      {list.data && (
        <div className='bg-muted/40 flex flex-wrap gap-4 rounded-xl border p-4 text-sm'>
          <span>
            {t('Wallet Balance')}{' '}
            <strong>{money(list.data.wallet_quota)}</strong>
          </span>
          <span>
            {t('Unused credit')} <strong>{money(unused)}</strong>
          </span>
          {unused > list.data.wallet_quota && (
            <span className='text-destructive'>
              {t('Unused credit exceeds your wallet balance.')}
            </span>
          )}
        </div>
      )}
      {list.data?.pending.map((offer) => (
        <div
          key={offer.id}
          className='flex flex-wrap items-center gap-3 rounded-xl border border-dashed p-4'
        >
          <Badge variant='secondary'>{t('Pending')}</Badge>
          <div className='flex-1'>
            <p className='font-medium'>
              {offer.name}
              {offer.percent > 0 &&
                ` · ${formatNumber(offer.percent, locale)}%`}
            </p>
            <p className='text-muted-foreground text-sm'>
              {offer.email ? (
                <>
                  {t('Invited email')} · {offer.email}
                </>
              ) : (
                <>
                  {t('User ID')} #{offer.user_id}
                </>
              )}{' '}
              · {t('Expires at')} {formatTimestamp(offer.expires_at)}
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
          title={t('No distributors yet')}
          description={t(
            'Eligible users can accept in Organization within 7 days.'
          )}
        />
      ) : (
        <>
          <p className='text-muted-foreground text-xs'>
            {t('This month')} · UTC+8
          </p>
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
                    {r.status === 'active' && !r.parent_paused
                      ? t('Active')
                      : t('Suspended')}
                  </Badge>
                  <div className='text-muted-foreground mt-1 text-xs'>
                    #{r.id} ·{' '}
                    {r.pricing_by_model
                      ? `${t('Per-model wholesale')} · ${formatNumber(r.quoted_models?.length ?? 0, locale)} ${t('Available models')}`
                      : `${t('Default purchase rate')} ${formatNumber((r.rates['*'] ?? 1) * 100, locale)}%`}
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
                <div className='flex flex-wrap gap-2'>
                  <GrantCreditDialog
                    id={props.id}
                    child={r}
                    wallet={list.data?.wallet_quota}
                  />
                  {list.data?.manage_children && (
                    <DistributorActions
                      id={props.id}
                      child={r}
                      data={list.data}
                    />
                  )}
                </div>
              </div>
            ))}
          </div>
        </>
      )}
    </div>
  )
}
