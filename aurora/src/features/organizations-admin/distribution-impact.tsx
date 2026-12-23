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
import { distributionPreviewRows } from './distribution-preview'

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
  const rows = distributionPreviewRows(impact, issues)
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
      className='max-h-[min(90dvh,var(--dialog-available-height))] min-w-0 overflow-y-auto data-[size=default]:max-w-[calc(100%-2rem)] data-[size=default]:sm:max-w-3xl'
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
        <Button
          type='button'
          className='ms-auto'
          size='sm'
          variant='outline'
          onClick={() => setIssues(!issues)}
        >
          {issues ? t('All models') : t('Only exceptions and changes')}
        </Button>
      </div>
      <div
        key={issues ? 'changes' : 'all'}
        className='max-h-[48dvh] min-w-0 overflow-auto text-sm'
      >
        {!rows.length && (
          <p className='text-muted-foreground py-4 text-center'>
            {issues ? t('No changes are listed') : t('No models found')}
          </p>
        )}
        {rows.map((row) => {
          const { name, cost } = row
          const reasons = []
          if (row.blocked) reasons.push(t('Blocked by parent'))
          if (row.unavailable) reasons.push(t('No available channel'))
          if (row.belowCost) reasons.push(t('Below cost'))
          if (row.lowRate)
            reasons.push(t('Below the highest supplier discount'))
          let tone = 'text-muted-foreground'
          if (reasons.length) tone = 'text-destructive'
          else if (row.missing) tone = 'text-amber-700 dark:text-amber-400'
          else if (added.has(name))
            tone = 'text-emerald-700 dark:text-emerald-400'
          if (row.missing) reasons.push(t('Missing supplier discount'))
          let status = row.chosen ? t('Available') : t('Not selected')
          if (removed.has(name) && !row.chosen) status = t('Removed')
          if (added.has(name)) status = t('Added')
          if (changed.has(name) && !added.has(name)) status = t('Price changes')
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
                <span className={tone}>{reasons.join(' · ') || status}</span>
              </div>
              <div className='text-muted-foreground flex flex-wrap gap-x-3 text-xs'>
                {row.chosen && cost?.min != null && cost.max != null && (
                  <span>
                    {t('Supplier discount range')}{' '}
                    {formatNumber(cost.min, locale)}% –{' '}
                    {formatNumber(cost.max, locale)}%
                  </span>
                )}
                {added.has(name) && reasons.length > 0 && t('Added')}{' '}
                {removed.has(name) && row.chosen && t('Removed')}{' '}
                {changed.has(name) && impact.prices[name] && (
                  <span>
                    {(reasons.length > 0 || added.has(name)) &&
                      t('Price changes')}{' '}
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
              {(row.chosen || changed.has(name)) &&
                Object.entries(impact.source_prices?.[name] ?? {}).map(
                  ([source, [previous, next]]) => (
                    <div
                      key={source}
                      className='text-muted-foreground flex flex-wrap items-center gap-x-2 text-xs'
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
