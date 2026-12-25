import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { toIntlLocale } from '@/i18n/languages'
import { Network } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { formatQuotaWithCurrency } from '@/lib/currency'
import { formatNumber, formatPercent, formatTimestamp } from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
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

export function DistributorNetwork(props: { id: number; userId?: number }) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const client = useQueryClient()
  const list = useQuery({
    queryKey: ['sub-resellers', props.id, props.userId],
    queryFn: listSubResellers,
    refetchInterval: (query) =>
      query.state.data?.management_request?.status === 'pending'
        ? 30_000
        : false,
  })
  const cancel = useMutation({
    mutationFn: cancelDistributorOffer,
    onSuccess: () => {
      void client.invalidateQueries({
        queryKey: ['sub-resellers', props.id, props.userId],
      })
    },
    onError: (e) => handleServerError(e),
  })
  const rows = list.data?.children ?? []
  const [search, setSearch] = useState('')
  const [status, setStatus] = useState('all')
  const [page, setPage] = useState(1)
  const statuses = {
    paused: t('Suspended'),
    pending: t('Awaiting acceptance'),
    setup: t('Set model prices'),
    direct: t('Direct top-up'),
    credit: t('No credit allocated'),
    active: t('Operating'),
  }
  const distributors = rows.map((r) => {
    // A direct top-up wallet pays from its own money, so a parent pause does not
    // stop it; only report it as suspended when that pause actually applies.
    const state: keyof typeof statuses =
      r.status !== 'active' || (r.parent_paused && !r.direct_wallet)
        ? 'paused'
        : r.pending_models || r.pending_percent
          ? 'pending'
          : r.awaiting_prices
            ? 'setup'
            : r.direct_wallet
              ? 'direct'
              : r.wallet_quota <= 0
                ? 'credit'
                : 'active'
    return { r, state }
  })
  const matches = distributors.filter(
    ({ r, state }) =>
      (status === 'all' || state === status) &&
      (r.name + ' #' + r.id).toLowerCase().includes(search.trim().toLowerCase())
  )
  const pages = Math.max(1, Math.ceil(matches.length / 10))
  const current = Math.min(page, pages)
  const visible = new Set(
    matches.slice((current - 1) * 10, current * 10).map(({ r }) => r.id)
  )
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
              'Invite a distributor → After acceptance, enable and price models → Grant credit if needed.'
            )}
          </p>
        </div>
        {list.data && !list.data.manage_children ? (
          <ManagementRequest
            orgId={props.id}
            request={list.data.management_request}
          />
        ) : (
          <InviteDistributorDialog id={props.id} data={list.data} />
        )}
      </div>
      {list.data && (
        <div className='bg-muted/40 flex flex-wrap gap-4 rounded-xl border p-4 text-sm'>
          <span>
            {list.data.wallet_source === 'direct'
              ? t('Direct top-up balance')
              : list.data.wallet_source === 'grant'
                ? t('Platform credit allowance')
                : list.data.wallet_source === 'legacy'
                  ? t('Original balance pending review')
                  : t('No funding mode selected')}{' '}
            <strong>{money(list.data.wallet_quota)}</strong>
          </span>
          <span>
            {t('Unused credit')} <strong>{money(unused)}</strong>
          </span>
          <span className='text-muted-foreground'>
            {t(
              'Only credit-funded requests debit your account. Direct top-ups are private to the distributor.'
            )}
          </span>
          {unused > list.data.wallet_quota && (
            <span className='text-destructive'>
              {t('Unused credit exceeds your wallet balance.')}
            </span>
          )}
        </div>
      )}
      <div className='flex flex-wrap items-center gap-2 text-sm'>
        <strong>
          {t('Distributors')} {formatNumber(rows.length)}
        </strong>
        {Object.entries(statuses).map(([key, label]) => (
          <Button
            size='sm'
            variant={status === key ? 'secondary' : 'ghost'}
            key={key}
            aria-pressed={status === key}
            onClick={() => {
              setPage(1)
              setStatus(status === key ? 'all' : key)
            }}
          >
            {label}{' '}
            {formatNumber(distributors.filter((d) => d.state === key).length)}
          </Button>
        ))}
        <span>
          {t('Pending invitations')}{' '}
          {formatNumber(list.data?.pending.length ?? 0)}
        </span>
      </div>
      {list.data?.pending.map((offer) => (
        <div
          key={offer.id}
          className='flex flex-wrap items-center gap-3 rounded-xl border border-dashed p-4'
        >
          <Badge variant='secondary'>{t('Invitation sent')}</Badge>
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
        list.data?.pending.length ? null : (
          <EmptyState
            icon={Network}
            bordered
            title={t('No distributors yet')}
            description={t(
              'Eligible users can accept in Organization within 7 days.'
            )}
          />
        )
      ) : (
        <>
          <p className='text-muted-foreground text-xs'>
            {t('Current month')} · UTC+8
          </p>
          <dl className='grid gap-3 sm:grid-cols-3'>
            {[
              [t('Monthly wholesale sales'), money(sales)],
              [t('My cost'), money(cost)],
              [t('Monthly gross profit'), money(sales - cost)],
            ].map(([label, value]) => (
              <div key={label} className='bg-muted/40 rounded-xl border p-4'>
                <dt className='text-muted-foreground text-sm'>{label}</dt>
                <dd className='mt-1 text-xl font-semibold tabular-nums'>
                  {value}
                </dd>
              </div>
            ))}
          </dl>
          <div className='flex flex-wrap gap-2'>
            <Input
              className='min-w-36 flex-1'
              aria-label={t('Search by name or ID')}
              placeholder={t('Search by name or ID')}
              value={search}
              onChange={(e) => {
                setSearch(e.target.value)
                setPage(1)
              }}
            />
            {(status !== 'all' || search) && (
              <Button
                variant='outline'
                onClick={() => {
                  setPage(1)
                  setStatus('all')
                  setSearch('')
                }}
              >
                {t('Clear filters')}
              </Button>
            )}
          </div>
          {!matches.length && (
            <p className='text-muted-foreground text-sm'>
              {t('No results found')}
            </p>
          )}
          <div className='divide-y rounded-xl border'>
            {distributors.map(({ r, state }) => (
              <div
                className={
                  visible.has(r.id)
                    ? 'flex flex-wrap items-center gap-4 p-4'
                    : 'hidden'
                }
                key={r.id}
              >
                <div className='min-w-44 flex-1'>
                  <span className='font-semibold'>{r.name}</span>{' '}
                  <Badge variant={state === 'active' ? 'secondary' : 'outline'}>
                    {statuses[state]}
                    {r.pending_percent > 0 &&
                      ' · ' + formatPercent(r.pending_percent)}
                  </Badge>
                  <div className='text-muted-foreground mt-1 text-xs'>
                    #{r.id} ·{' '}
                    {r.pricing_by_model
                      ? `${t('Enabled models')} · ${formatNumber(r.quoted_models?.length ?? 0, locale)}`
                      : `${t('Default purchase rate')} ${formatPercent((r.rates['*'] ?? 1) * 100)}`}
                  </div>
                </div>
                <dl className='grid grow grid-cols-2 gap-3 text-sm tabular-nums'>
                  <div>
                    <dt className='text-muted-foreground'>
                      {r.direct_wallet && !r.wallet_quota
                        ? t('Funding mode')
                        : t('Credit from primary distributor')}
                    </dt>
                    <dd>
                      {r.direct_wallet && !r.wallet_quota
                        ? t('Direct top-up')
                        : money(r.wallet_quota)}
                    </dd>
                  </div>
                  <div>
                    <dt className='text-muted-foreground'>
                      {t('Monthly gross profit')}
                    </dt>
                    <dd>{money(r.sales - r.cost)}</dd>
                  </div>
                </dl>
                <details className='text-muted-foreground order-last basis-full text-xs'>
                  <summary className='cursor-pointer'>
                    {t('Current month')} · {t('Monthly wholesale sales')} /{' '}
                    {t('My cost')}
                  </summary>
                  <p className='mt-2'>
                    {t('Monthly wholesale sales')} {money(r.sales)} ·{' '}
                    {t('My cost')} {money(r.cost)} · {t('Monthly gross profit')}{' '}
                    {money(r.sales - r.cost)}
                  </p>
                </details>
                <div className='flex flex-wrap gap-2'>
                  {(!r.direct_wallet || r.wallet_quota > 0) && (
                    <GrantCreditDialog
                      canReclaim={!!list.data?.manage_children}
                      child={r}
                      wallet={list.data?.wallet_quota}
                    />
                  )}
                  {list.data?.manage_children && (
                    <DistributorActions child={r} data={list.data} />
                  )}
                </div>
              </div>
            ))}
          </div>
          {pages > 1 && (
            <div className='flex items-center justify-end gap-2'>
              <Button
                variant='outline'
                disabled={current === 1}
                onClick={() => setPage(current - 1)}
              >
                {t('Previous')}
              </Button>
              {formatNumber(current)} / {formatNumber(pages)}
              <Button
                variant='outline'
                disabled={current === pages}
                onClick={() => setPage(current + 1)}
              >
                {t('Next')}
              </Button>
            </div>
          )}
        </>
      )}
    </div>
  )
}
