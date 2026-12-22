import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { toIntlLocale } from '@/i18n/languages'
import { useTranslation } from 'react-i18next'
import { formatNumber } from '@/lib/format'
import { useSourceReview } from '@/hooks/use-source-review'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/confirm-dialog'
import {
  formatLimitBadges,
  limitToDraft,
} from '@/components/custom-org-model-limit-fields'
import { SourceTags } from '@/components/distributor-sources'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { getDistributionAlerts, type DistributionImpact } from './api'

export function DistributionAlerts(props: {
  state: string
  select: (value: string) => void
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const query = useQuery({
    queryKey: ['admin-organizations', 'alerts'],
    queryFn: getDistributionAlerts,
  })
  if (query.isError) return <ErrorState onRetry={() => void query.refetch()} />
  if (!query.data) return <LoadingState />
  const labels = {
    below: t('Below cost'),
    empty: t('Insufficient balance'),
    debt: t('Outstanding balances'),
    unavailable: t('No available models'),
  }
  return (
    <div className='mb-4 flex flex-wrap gap-2'>
      {Object.entries(labels).map(([key, label]) => (
        <Button
          key={key}
          size='sm'
          aria-pressed={props.state === key}
          variant={props.state === key ? 'default' : 'outline'}
          onClick={() => props.select(props.state === key ? '' : key)}
        >
          {label} · {formatNumber(query.data[key], locale)}
        </Button>
      ))}
    </div>
  )
}

export function ImpactDialog(props: {
  stale?: boolean
  refresh?: () => void
  data: DistributionImpact
  cancel: () => void
  save: () => void
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const [issues, setIssues] = useState(true)
  const impact = props.data
  const allowed = new Set(impact.allowed)
  const selected = new Set(impact.selected)
  const routed = new Set(impact.routed)
  const below = new Set(impact.below)
  const added = new Set(impact.added)
  const removed = new Set(impact.removed)
  const changed = new Set(impact.repriced)
  const review = useSourceReview(
    impact.sources,
    Object.fromEntries(
      [...added, ...changed]
        .filter(
          (name) =>
            added.has(name) ||
            impact.prices[name]?.[0] !== impact.prices[name]?.[1]
        )
        .map((name) => [name, impact.prices[name]])
    )
  )
  const count = (n: number) => formatNumber(n, locale)
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => {
        if (!open) props.cancel()
      }}
      disabled={props.stale || review.blocked}
      handleConfirm={props.save}
      title={t('Review distribution changes')}
      confirmText={t('Save')}
      className='sm:max-w-3xl'
      desc={t(
        'Potentially affected distributors and customers: {{children}} / {{customers}}',
        { children: count(impact.children), customers: count(impact.customers) }
      )}
    >
      {review.review}
      {props.stale && (
        <p role='alert' className='text-destructive text-sm'>
          {t('Settings changed. Reload before saving.')}{' '}
          {props.refresh && (
            <Button type='button' variant='outline' onClick={props.refresh}>
              {t('Refresh')}
            </Button>
          )}
        </p>
      )}
      <div className='flex flex-wrap items-center gap-3 text-sm'>
        <span>
          {t('Added')} · {count(added.size)}
        </span>
        <span>
          {t('Removed')} · {count(removed.size)}
        </span>
        <span>
          {t('Price changes')} · {count(changed.size)}
        </span>
        <Button size='sm' variant='outline' onClick={() => setIssues(!issues)}>
          {issues ? t('All models') : t('Only exceptions and changes')}
        </Button>
      </div>
      <div className='max-h-[48vh] overflow-auto text-sm'>
        {impact.models.map((name) => {
          const reasons = []
          const cost = impact.costs?.[name.toLowerCase()]
          const rate = impact.rates?.[name]
          if (selected.has(name) && routed.has(name) && cost?.missing)
            reasons.push(t('Missing supplier discount'))
          if (
            selected.has(name) &&
            rate != null &&
            cost?.max != null &&
            rate * 100 + 1e-8 < cost.max &&
            !Object.values(impact.source_prices?.[name] ?? {}).some(
              ([, next]) => next !== rate
            )
          )
            reasons.push(t('Below the highest supplier discount'))
          if (!allowed.has(name)) reasons.push(t('Blocked by parent'))
          if (!selected.has(name)) reasons.push(t('Not selected'))
          if (!routed.has(name)) reasons.push(t('No available channel'))
          if (below.has(name)) reasons.push(t('Below cost'))
          if (
            issues &&
            !reasons.length &&
            !added.has(name) &&
            !removed.has(name) &&
            !changed.has(name)
          )
            return null
          const local = formatLimitBadges(
            limitToDraft(impact.limits?.[name]),
            t
          )
          const parent = formatLimitBadges(
            limitToDraft(impact.parent_limits?.[name]),
            t
          )
          return (
            <div key={name} className='border-b py-2'>
              <div className='flex flex-wrap justify-between gap-1'>
                <strong className='break-all'>{name}</strong>
                <span
                  className={
                    reasons.length
                      ? 'text-destructive'
                      : 'text-muted-foreground'
                  }
                >
                  {reasons.join(' · ') || t('Available')}
                </span>
              </div>
              <div className='text-muted-foreground text-xs'>
                {cost?.min != null && cost.max != null && (
                  <span>
                    {t('Supplier discount range')}{' '}
                    {formatNumber(cost.min, locale)}% –{' '}
                    {formatNumber(cost.max, locale)}% ·{' '}
                  </span>
                )}
                {added.has(name) && t('Added')}{' '}
                {removed.has(name) && t('Removed')}{' '}
                {changed.has(name) && impact.prices[name] && (
                  <span>
                    {t('Price changes')} ·{' '}
                    {impact.prices[name]
                      .map((rate) => formatNumber(rate * 100, locale) + '%')
                      .join(' → ')}
                  </span>
                )}{' '}
                {local.join(' · ')}{' '}
                {parent.length > 0 &&
                  t('Parent limits: {{limits}}', {
                    limits: parent.join(' · '),
                  })}
              </div>
              {Object.entries(impact.source_prices?.[name] ?? {}).map(
                ([source, [previous, next]]) => (
                  <div
                    key={source}
                    className='text-muted-foreground flex items-center gap-2 text-xs'
                  >
                    <SourceTags sources={[source]} />
                    {formatNumber(previous * 100, locale)}% →{' '}
                    {formatNumber(next * 100, locale)}%
                  </div>
                )
              )}
            </div>
          )
        })}
      </div>
    </ConfirmDialog>
  )
}
