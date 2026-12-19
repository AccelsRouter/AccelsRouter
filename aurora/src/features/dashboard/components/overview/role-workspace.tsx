import { Link } from '@tanstack/react-router'
import { KeyRound, ShieldCheck } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { formatQuotaWithCurrency } from '@/lib/currency'
import { distributorTierLabel } from '@/lib/distributor'
import { Button } from '@/components/ui/button'
import type { OrgContext } from '@/features/organization-console/api'
import type { OrgSelf } from '@/features/organization-console/types'

export function RoleWorkspace(props: {
  isAdmin: boolean
  context?: OrgContext
  org?: OrgSelf | null
  username?: string
}) {
  const { t } = useTranslation()
  const context = props.context
  const org = props.org
  const isAdmin = props.isAdmin
  const distributor = context?.is_reseller_admin
  const member = context?.is_org_member
  const finance = distributor || org?.is_owner || org?.role === 'admin'
  const direct = context?.org_funding_mode === 'direct'
  return (
    <>
      {isAdmin && (
        <section className='bg-card flex flex-wrap items-center gap-3 rounded-2xl border p-5'>
          <h2 className='mr-auto flex items-center gap-2 font-semibold'>
            <ShieldCheck className='text-primary size-5' />
            {t('Platform administration')}
          </h2>
          <Button variant='outline' render={<Link to='/organizations' />}>
            {t('Organizations')}
          </Button>
          <Button variant='outline' render={<Link to='/channels' />}>
            {t('Channels')}
          </Button>
          <Button variant='outline' render={<Link to='/usage-logs' />}>
            {t('Usage Logs')}
          </Button>
        </section>
      )}
      {(distributor || member) && (
        <section className='from-primary/5 to-card space-y-5 rounded-2xl border bg-gradient-to-br p-5 sm:p-6'>
          <div className='flex flex-wrap items-center justify-between gap-4'>
            <div>
              <p className='text-muted-foreground text-sm'>
                {distributor
                  ? distributorTierLabel(context?.parent_reseller_id, t)
                  : t('My Organization')}
              </p>
              <h2 className='mt-1 text-xl font-semibold'>
                {org?.name || props.username}
              </h2>
            </div>
            {org && finance && (
              <div>
                <p className='text-muted-foreground text-sm'>
                  {context?.parent_reseller_id
                    ? org.direct_wallet
                      ? t('Platform balance')
                      : t('Available credit')
                    : t('Wallet Balance')}
                </p>
                <p className='mt-1 text-xl font-semibold tabular-nums'>
                  {formatQuotaWithCurrency(org.wallet_quota)}
                </p>
              </div>
            )}
          </div>
          {distributor && org?.month && (
            <dl className='grid grid-cols-2 gap-3 md:grid-cols-4'>
              {[
                [t('Wholesale sales'), org.month.sales],
                [t('Gross margin'), org.month.sales - org.month.cost],
                [t('Commission'), org.month.commission],
                [t('Processing fees'), org.month.fees],
              ].map(([name, amount]) => (
                <div
                  key={name}
                  className='bg-background/70 rounded-lg border p-3'
                >
                  <dt className='text-muted-foreground text-xs'>
                    {name} · {org.month?.period}
                  </dt>
                  <dd className='mt-1 font-semibold tabular-nums'>
                    {formatQuotaWithCurrency(Number(amount))}
                  </dd>
                </div>
              ))}
            </dl>
          )}
          {distributor && org && (
            <div className='flex flex-wrap items-center gap-3 text-sm'>
              <span>
                {t('Available models')} · {org.catalog?.length ?? '—'}
              </span>
              {(!!org.pending_percent || !!org.pending_models) && (
                <Link
                  className='text-primary underline'
                  to='/organization'
                  search={{ view: 'reseller' }}
                >
                  {t('Pending price change')}
                </Link>
              )}
              {org.parent_paused && !org.direct_wallet && (
                <span className='text-destructive'>
                  {t('Paused by parent')}
                </span>
              )}
              {!!context?.parent_reseller_id && org.wallet_quota <= 0 && (
                <Link
                  className='text-primary underline'
                  to='/organization'
                  search={{ view: 'reseller' }}
                >
                  {t('Direct top-up')}
                </Link>
              )}
            </div>
          )}
          {member && !distributor && context?.is_reseller_customer && (
            <p className='text-muted-foreground text-sm'>
              {context.reseller_name} ·{' '}
              {direct ? t('Direct top-up') : t('Prepaid')}
              {!direct &&
                finance &&
                ' · ' + t('Contact your distributor for prepaid credit.')}
            </p>
          )}
          <div className='flex flex-wrap gap-2'>
            {member && !distributor && context?.can_top_up_org && (
              <Button render={<Link to='/wallet' />}>{t('Top Up')}</Button>
            )}
            {distributor && (
              <Button
                render={
                  <Link
                    to='/organization'
                    search={{ view: 'reseller', tab: 'customers' }}
                  />
                }
              >
                {t('Customers')}
              </Button>
            )}
            {distributor && !context?.parent_reseller_id && (
              <Button
                variant='outline'
                render={
                  <Link
                    to='/organization'
                    search={{ view: 'reseller', tab: 'network' }}
                  />
                }
              >
                {t('Tier 2 distributors')}
              </Button>
            )}
            <Button
              variant={distributor ? 'outline' : 'default'}
              render={
                <Link
                  to='/organization'
                  search={{
                    view: distributor ? 'reseller' : 'org',
                    tab: 'keys',
                  }}
                />
              }
            >
              <KeyRound />
              {t('API Keys')}
            </Button>
            {(distributor || org?.is_owner || org?.role === 'admin') && (
              <Button
                variant='outline'
                render={
                  <Link
                    to='/organization'
                    search={{
                      view: distributor ? 'reseller' : 'org',
                      tab: 'usage',
                    }}
                  />
                }
              >
                {t('Usage')}
              </Button>
            )}
            {distributor &&
              (!context?.parent_reseller_id ||
                org?.direct_pay_enabled ||
                org?.can_view_earnings) && (
                <Button
                  variant='outline'
                  render={
                    <Link
                      to='/organization'
                      search={{ view: 'reseller', tab: 'earnings' }}
                    />
                  }
                >
                  {t('Earnings')}
                </Button>
              )}
            {member && distributor && (
              <Button
                variant='outline'
                render={<Link to='/organization' search={{ view: 'org' }} />}
              >
                {t('My Organization')}
              </Button>
            )}
          </div>
        </section>
      )}
    </>
  )
}
