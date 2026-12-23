import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { matchesSource } from '@/lib/distributor-sources'
import { formatNumber, formatPercent } from '@/lib/format'
import {
  applyWholesalePatch,
  ratioForSource,
  sourceRateKey,
} from '@/lib/wholesale-ratio'
import { useSourceReview } from '@/hooks/use-source-review'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { DistributorRateInput } from '@/components/distributor-rate-input'
import { SourceFilter, SourceTags } from '@/components/distributor-sources'
import type {
  SubReseller,
  DistributorNetworkData,
} from '@/features/organization-console/api'
import { rate } from './lib/distributor-forms'

type Rates = Record<string, number>
function Changes(props: { rates: Rates; pending: Rates }) {
  const { t } = useTranslation()
  const next = applyWholesalePatch(props.rates, props.pending)
  return (
    <ul className='max-h-[40vh] overflow-auto text-sm'>
      {Object.entries(props.pending).map(([key, pct]) => {
        const source = key.startsWith('~source/')
          ? key.slice(8, key.indexOf('/', 8))
          : ''
        const name = source ? key.slice(key.indexOf('/', 8) + 1) : key
        const old = ratioForSource(name, source, props.rates)
        const effective = ratioForSource(name, source, next)
        return (
          <li
            key={key}
            className='flex flex-wrap justify-between gap-2 border-b py-2'
          >
            <span className='break-all'>
              {name} {source && <SourceTags sources={[source]} />}
            </span>
            <span>
              {formatPercent(old * 100)} → {formatPercent(effective * 100)}{' '}
              {!pct && t('Use default')}
            </span>
          </li>
        )
      })}
    </ul>
  )
}
export function PendingModels(props: {
  rates: Rates
  pending: Rates
  saving: boolean
  decide: (action: 'accept_models' | 'decline_models') => void
}) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  return (
    <div className='flex flex-wrap items-center gap-3 rounded-lg border p-3'>
      <strong>
        {t('Per-model wholesale')} · {t('Pending')} (
        {formatNumber(Object.keys(props.pending).length)})
      </strong>
      <Button onClick={() => setOpen(true)}>{t('Review changes')}</Button>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title={t('Per-model wholesale')}
        desc={t(
          'Accepting changes your cost for new requests. Review customer prices first.'
        )}
        isLoading={props.saving}
        confirmText={t('Accept')}
        handleConfirm={() => props.decide('accept_models')}
      >
        <Changes {...props} />
        <Button
          variant='outline'
          disabled={props.saving}
          onClick={() => props.decide('decline_models')}
        >
          {t('Decline')}
        </Button>
      </ConfirmDialog>
    </div>
  )
}

export function ModelRates(props: {
  child: SubReseller
  data: DistributorNetworkData
  close: () => void
  saving: boolean
  submit: (models: Rates) => void
}) {
  const { t } = useTranslation()
  const [filter, setFilter] = useState('')
  const [bulk, setBulk] = useState('')
  const [selected, setSelected] = useState(new Set<string>())
  const [draft, setDraft] = useState<Record<string, string>>({})
  const [changed, setChanged] = useState(false)
  const child = props.child
  const patch: Rates = Object.create(null)
  const draftRates = applyWholesalePatch(
    child.rates,
    Object.fromEntries(
      Object.entries(draft).map(([key, value]) => [key, Number(value)])
    )
  )
  const rows = Array.from(
    new Set(
      (child.catalog ?? props.data.catalog).map((m) => m.trim().toLowerCase())
    )
  )
    .sort()
    .flatMap((name) => [
      { name, source: '', key: name },
      ...(child.sources?.[name] ?? [])
        .filter(Boolean)
        .map((source) => ({ name, source, key: sourceRateKey(name, source) })),
    ])
    .map(({ name, source, key }) => {
      const exact = child.rates['=' + key]
      const initial = exact ? String(Math.round(exact * 100)) : ''
      const value = Object.hasOwn(draft, key) ? draft[key] : initial
      const cost = ratioForSource(name, source, props.data.rates) * 100
      const inheritedRate = { ...draftRates }
      delete inheritedRate['=' + key]
      const fallback = Math.round(
        ratioForSource(name, source, inheritedRate) * 100
      )
      const next = value === '' ? fallback : Number(value)
      const dirty = value !== initial
      if (dirty) patch[key] = Number(value)
      const invalid =
        dirty &&
        ((value !== '' && !rate.safeParse(value).success) || next + 1e-8 < cost)
      return {
        key,
        name,
        source,
        value,
        cost,
        fallback,
        dirty,
        invalid,
        unpriced:
          !!child.pricing_by_model &&
          !child.quoted_models?.some((quoted) => quoted.toLowerCase() === name),
        current: ratioForSource(name, source, child.rates) * 100,
      }
    })
  const [source, setSource] = useState('all')
  const review = useSourceReview(child.sources, patch)
  const visible = rows.filter(
    (r) =>
      (source === 'all' ||
        (source === 'mixed'
          ? matchesSource(source, child.sources?.[r.name])
          : r.source === source)) &&
      (!changed || r.dirty) &&
      r.name.includes(filter.trim().toLowerCase())
  )
  const targets = visible.filter((r) => selected.has(r.key))
  const apply = (value: string) =>
    setDraft({
      ...draft,
      ...Object.fromEntries(targets.map((r) => [r.key, value])),
    })
  const count = Object.keys(patch).length
  const invalid = rows.filter((row) => row.invalid)
  const pending = child.pending_models
  return (
    <ConfirmDialog
      open
      onOpenChange={(o) => {
        if (!o && !props.saving) props.close()
      }}
      className='max-h-[92dvh] overflow-auto sm:max-w-3xl'
      title={child.name + ' · ' + t('Per-model wholesale')}
      desc={t(
        'Increases require acceptance. Reductions apply to new requests immediately.'
      )}
      confirmText={
        pending ? t('Close') : t('Save') + ' (' + formatNumber(count) + ')'
      }
      disabled={!pending && (review.blocked || !count || invalid.length > 0)}
      isLoading={props.saving}
      handleConfirm={() => (pending ? props.close() : props.submit(patch))}
    >
      {pending ? (
        <Changes rates={child.rates} pending={pending} />
      ) : (
        <>
          <div className='flex items-center gap-2'>
            <SourceFilter value={source} change={setSource} />
            <Input
              aria-label={t('Search models')}
              placeholder={t('Search models')}
              value={filter}
              onChange={(e) => setFilter(e.target.value)}
            />
            <Button
              variant={changed ? 'default' : 'outline'}
              onClick={() => setChanged(!changed)}
            >
              {t('Changes')} ({formatNumber(count)})
            </Button>
          </div>
          <div className='flex flex-wrap items-center gap-2'>
            <Button
              variant='outline'
              size='sm'
              onClick={() => setSelected(new Set(visible.map((r) => r.key)))}
            >
              {t('Select all')} ({formatNumber(visible.length)})
            </Button>
            <Button
              variant='ghost'
              size='sm'
              onClick={() => setSelected(new Set())}
            >
              {t('Clear selection')}
            </Button>
            <DistributorRateInput
              className='w-24'
              aria-label={t('Purchase rate (%)')}
              placeholder='85'
              inputMode='numeric'
              value={bulk}
              onChange={(e) => setBulk(e.target.value)}
            />
            <Button
              size='sm'
              disabled={!targets.length || !rate.safeParse(bulk).success}
              onClick={() => apply(bulk)}
            >
              {t('Apply to selected')} ({formatNumber(targets.length)})
            </Button>
            <Button
              variant='outline'
              size='sm'
              disabled={!targets.length}
              onClick={() => apply('')}
            >
              {t('Use default')}
            </Button>
          </div>
          {review.review}
          {child.pricing_by_model && (
            <p className='text-muted-foreground text-xs'>
              {t(
                'Set a model price to enable it; source-specific prices alone do not enable a model.'
              )}
            </p>
          )}
          {invalid.length > 0 && (
            <p role='alert' className='text-destructive text-xs'>
              {t('Review changes')} · {invalid.map((r) => r.name).join(', ')}
            </p>
          )}
          <div className='max-h-[42dvh] overflow-auto rounded-md border text-sm'>
            <div className='bg-muted sticky top-0 z-10 grid grid-cols-[1fr_15%_17%_26%] gap-1 p-2 text-xs'>
              <span>{t('Model')}</span>
              <span>{t('Cost')}</span>
              <span>{t('Current')}</span>
              <span>{t('Purchase rate (%)')}</span>
            </div>
            {visible.length === 0 && (
              <p className='p-4'>{t('No models found')}</p>
            )}
            {visible.map((row) => (
              <div
                key={row.key}
                className='grid grid-cols-[1fr_15%_17%_26%] items-center gap-1 border-t p-2'
              >
                <label className='flex min-w-0 items-center gap-2 break-all'>
                  <Checkbox
                    checked={selected.has(row.key)}
                    onCheckedChange={(checked) => {
                      const next = new Set(selected)
                      if (checked) next.add(row.key)
                      else next.delete(row.key)
                      setSelected(next)
                    }}
                  />
                  <span>
                    {row.name}
                    <br />
                    <SourceTags
                      sources={
                        row.source ? [row.source] : child.sources?.[row.name]
                      }
                    />
                  </span>
                </label>
                <span>{formatPercent(row.cost)}</span>
                <span>
                  {row.unpriced ? t('Not priced') : formatPercent(row.current)}
                </span>
                <DistributorRateInput
                  aria-label={
                    row.name + (row.source ? ' · ' + row.source : '') + ' %'
                  }
                  aria-invalid={row.invalid}
                  inputMode='numeric'
                  value={row.value}
                  placeholder={String(row.fallback)}
                  onChange={(e) =>
                    setDraft({ ...draft, [row.key]: e.target.value })
                  }
                />
                {row.invalid && (
                  <span className='text-destructive col-span-full text-end text-xs'>
                    {row.value && !rate.safeParse(row.value).success
                      ? '1–200%'
                      : t('Below cost')}
                  </span>
                )}
              </div>
            ))}
          </div>
          <p className='text-muted-foreground text-xs'>
            {t(
              'Clear a rate to use the default. The placeholder shows the inherited rate.'
            )}
          </p>
        </>
      )}
    </ConfirmDialog>
  )
}
