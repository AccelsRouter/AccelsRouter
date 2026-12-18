import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Network, Plus, Loader2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { useAuthStore } from '@/stores/auth-store'
import { formatQuotaWithCurrency, quotaFromUSD } from '@/lib/currency'
import { formatNumber, formatTimestamp } from '@/lib/format'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { EmptyState } from '@/components/empty-state'
import {
  distributorOffers,
  cancelDistributorOffer,
  resolveDistributorOffer,
  listSubResellers,
  inviteDistributor,
  grantDistributor,
  type DistributorOffer,
  type SubReseller,
} from '@/features/organization-console/api'
import { Field, MONEY_OPTS } from '@/features/organization-console/shared'

export function DistributorInvitations() {
  const { t } = useTranslation()
  const user = useAuthStore((s) => s.auth.user?.id)
  const [selected, setSelected] = useState<DistributorOffer>()
  const offers = useQuery({
    queryKey: ['distributor-offers', user],
    queryFn: distributorOffers,
    enabled: !!user,
  })
  const decision = useMutation({
    mutationFn: ({ id, accept }: { id: number; accept: boolean }) =>
      resolveDistributorOffer(id, accept),
    onSuccess: (_, v) => {
      if (v.accept) {
        useAuthStore.getState().auth.reset()
        window.location.assign('/sign-in')
      } else {
        void offers.refetch()
      }
    },
    onError: (e) => toast.error(e.message),
  })
  return (
    <>
      {offers.data?.map((o) => (
        <section
          key={o.id}
          className='bg-primary/5 border-primary/20 flex flex-wrap items-center justify-between gap-3 rounded-xl border p-4'
        >
          <div>
            <p className='font-semibold'>
              {o.parent_name} · {t('Tier 2 distributor')} · {o.name}
            </p>
            <p className='text-muted-foreground text-sm'>
              {t('Purchase rate')} {formatNumber(o.percent)}% ·{' '}
              {t('Expires at')} {formatTimestamp(o.expires_at)}
            </p>
          </div>
          <div className='flex gap-2'>
            <Button
              variant='outline'
              disabled={decision.isPending}
              onClick={() => decision.mutate({ id: o.id, accept: false })}
            >
              {t('Decline')}
            </Button>
            <Button
              onClick={() => setSelected(o)}
              disabled={decision.isPending}
            >
              {t('Accept invitation')}
            </Button>
          </div>
        </section>
      ))}
      <ConfirmDialog
        open={!!selected}
        onOpenChange={(open) => {
          if (!open) setSelected(undefined)
        }}
        title={selected?.name}
        desc={t(
          'Accepting disables personal API keys and requires signing in again.'
        )}
        confirmText={t('Accept invitation')}
        isLoading={decision.isPending}
        handleConfirm={() =>
          selected && decision.mutate({ id: selected.id, accept: true })
        }
      />
    </>
  )
}

export function DistributorNetwork({ id }: { id: number }) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const list = useQuery({
    queryKey: ['sub-resellers', id],
    queryFn: listSubResellers,
  })
  const [dialog, setDialog] = useState<'invite' | SubReseller>()
  const [name, setName] = useState('')
  const [user, setUser] = useState('')
  const [rate, setRate] = useState('100')
  const [usd, setUsd] = useState('')
  const [request, setRequest] = useState('')
  const quota = quotaFromUSD(Number(usd) || 0)
  const child = typeof dialog === 'object' ? dialog : null
  const submit = useMutation({
    mutationFn: () =>
      child
        ? grantDistributor(child.id, quota, request)
        : inviteDistributor(Number(user), name.trim(), Number(rate)),
    onSuccess: () => {
      void list.refetch()
      if (child) {
        void client.invalidateQueries({ queryKey: ['reseller-ledger'] })
      } else {
        toast.success(
          t('Eligible users can accept in Organization within 7 days.')
        )
      }
      setDialog(undefined)
      setName('')
      setRate('100')
      setUser('')
      setUsd('')
    },
    onError: (e) => toast.error(e.message),
  })
  const cancel = useMutation({
    mutationFn: cancelDistributorOffer,
    onSuccess: () => {
      void list.refetch()
    },
    onError: (e) => toast.error(e.message),
  })
  const rows = list.data?.children ?? []
  const sales = rows.reduce((n, row) => n + row.sales, 0)
  const cost = rows.reduce((n, row) => n + row.cost, 0)
  const money = (value: number) => formatQuotaWithCurrency(value, MONEY_OPTS)
  const invalid = child
    ? !Number.isSafeInteger(quota) || quota <= 0
    : !Number.isSafeInteger(Number(user)) ||
      Number(user) <= 0 ||
      name.trim().length < 3 ||
      !Number.isInteger(Number(rate)) ||
      Number(rate) < 1 ||
      Number(rate) > 200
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
        <Button onClick={() => setDialog('invite')}>
          <Plus />
          {t('Invite distributor')}
        </Button>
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
      {list.isLoading ? (
        <Loader2 className='mx-auto animate-spin' />
      ) : list.isError ? (
        <Button variant='outline' onClick={() => list.refetch()}>
          {t('Retry')}
        </Button>
      ) : rows.length === 0 ? (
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
                <Button
                  variant='outline'
                  disabled={r.status !== 'active'}
                  onClick={() => {
                    setRequest(crypto.randomUUID())
                    setUsd('')
                    setDialog(r)
                  }}
                >
                  {t('Grant credit')}
                </Button>
              </div>
            ))}
          </div>
        </>
      )}
      <ConfirmDialog
        open={!!dialog}
        onOpenChange={(open) => {
          if (!open) setDialog(undefined)
        }}
        title={child ? child.name : t('Invite distributor')}
        desc={
          child
            ? t(
                'Credit limits are consumed per request. Your wallet pays at your cost price.'
              )
            : t(
                'The rate is a percentage of list price. Requests below cost are blocked.'
              )
        }
        disabled={invalid}
        confirmText={child ? t('Grant credit') : t('Invite distributor')}
        isLoading={submit.isPending}
        handleConfirm={() => submit.mutate()}
      >
        {child ? (
          <div className='space-y-2'>
            <Field label={t('Amount (USD)')}>
              <Input
                aria-label={t('Amount (USD)')}
                type='number'
                min='0'
                value={usd}
                onChange={(e) => setUsd(e.target.value)}
              />
            </Field>
            {!invalid && (
              <p className='text-muted-foreground text-sm'>
                {money(child.wallet_quota)} →{' '}
                {money(child.wallet_quota + quota)}
              </p>
            )}
          </div>
        ) : (
          <div className='space-y-3'>
            <Field label={t('User ID')}>
              <Input
                aria-label={t('User ID')}
                inputMode='numeric'
                value={user}
                onChange={(e) => setUser(e.target.value)}
              />
            </Field>
            <Field label={t('Organization name')}>
              <Input
                aria-label={t('Organization name')}
                maxLength={64}
                value={name}
                onChange={(e) => setName(e.target.value)}
              />
            </Field>
            <Field label={t('Purchase rate') + ' (%)'}>
              <Input
                aria-label={t('Purchase rate')}
                type='number'
                min={1}
                max={200}
                value={rate}
                onChange={(e) => setRate(e.target.value)}
              />
            </Field>
          </div>
        )}
      </ConfirmDialog>
    </div>
  )
}
