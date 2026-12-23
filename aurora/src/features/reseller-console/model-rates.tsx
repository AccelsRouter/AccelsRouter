import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { matchesSource } from '@/lib/distributor-sources'
import { formatNumber, formatPercent } from '@/lib/format'
import {
  applyWholesalePatch,
  ratioForSource,
  percentInput,
} from '@/lib/wholesale-ratio'
import { useSourceReview } from '@/hooks/use-source-review'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { DistributorRateInput } from '@/components/distributor-rate-input'
import { SourceFilter, SourceTags } from '@/components/distributor-sources'
import type {
  SubReseller,
  DistributorNetworkData,
} from '@/features/organization-console/api'
import { rate } from './lib/distributor-forms'
import { modelQuote, type Draft } from './lib/model-quote'

type Rates = Record<string, number>
function Changes(props: { rates: Rates; pending: Rates; byModel?: boolean }) {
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
              {props.byModel && !props.rates['=' + name]
                ? t('Disabled')
                : formatPercent(old * 100)}{' '}
              →{' '}
              {props.byModel && !next['=' + name]
                ? t('Disabled')
                : formatPercent(effective * 100)}{' '}
              {!pct && (source || !props.byModel) && t('Use default')}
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
  byModel?: boolean
  saving: boolean
  decide: (action: 'accept_models' | 'decline_models') => void
}) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  return (
    <div className='flex flex-wrap items-center gap-3 rounded-lg border p-3'>
      <strong>
        {t('Per-model wholesale')} · {t('Review changes')} (
        {formatNumber(Object.keys(props.pending).length)})
      </strong>
      <Button onClick={() => setOpen(true)}>{t('Review changes')}</Button>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        className='data-[size=default]:sm:max-w-2xl'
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
  const { child, data, saving } = props
  const [filter, setFilter] = useState('')
  const [source, setSource] = useState('all')
  const [view, setView] = useState('all')
  const [selected, setSelected] = useState(new Set<string>())
  const [draft, setDraft] = useState<Draft>({})
  const [bulk, setBulk] = useState('')
  const [points, setPoints] = useState('5')
  const [closing, setClosing] = useState(false)
  const pending = child.pending_models
  const quoted = new Set(child.quoted_models?.map((n) => n.toLowerCase()))
  const names = Array.from(
    new Set((child.catalog ?? data.catalog).map((n) => n.trim().toLowerCase()))
  ).sort()
  const rows = names.map((name) =>
    modelQuote(
      name,
      child.sources?.[name] ?? [],
      data.rates,
      child.rates,
      !child.pricing_by_model || quoted.has(name),
      !!child.pricing_by_model,
      draft
    )
  )
  const changed = rows.filter((r) => r.dirty)
  const patch: Rates = Object.create(null)
  for (const row of changed) Object.assign(patch, row.patch)
  const disabled = changed.filter((r) => !r.enabled)
  const review = useSourceReview(
    child.sources,
    patch,
    disabled.length
      ? t('I reviewed access and pricing for all listed sources.')
      : undefined
  )
  const invalid = changed.filter((r) => r.invalid || r.below)
  const approvals = changed.reduce((n, r) => n + r.approvals, 0)
  const immediate = changed.reduce((n, r) => n + r.immediate, 0)
  const filters = [
    { key: 'all', label: t('All'), items: rows },
    { key: 'on', label: t('Enabled'), items: rows.filter((r) => r.enabled) },
    { key: 'off', label: t('Disabled'), items: rows.filter((r) => !r.enabled) },
    {
      key: 'pending',
      label: t('Awaiting acceptance'),
      items: rows.filter(
        (r) =>
          r.approvals ||
          [r.name, ...r.parts.map((p) => p.key)].some(
            (k) => pending && Object.hasOwn(pending, k)
          )
      ),
    },
    { key: 'changes', label: t('Modified'), items: changed },
  ]
  const visible = (filters.find((f) => f.key === view)?.items ?? rows).filter(
    (r) =>
      matchesSource(source, r.sources.length ? r.sources : undefined) &&
      r.name.includes(filter.trim().toLowerCase())
  )
  const targets = visible.filter((r) => selected.has(r.name))
  const update = (key: string, value: string | null) =>
    setDraft({ ...draft, [key]: value })
  const apply = (price: (r: (typeof rows)[number]) => string | null) => {
    setDraft({
      ...draft,
      ...Object.fromEntries(targets.map((r) => [r.name, price(r)])),
    })
    setSelected(new Set())
    setView('all')
  }
  const save = () => props.submit(patch)
  return (
    <>
      <ConfirmDialog
        open
        onOpenChange={(o) => {
          if (!o && !saving) props.close()
        }}
        className='min-w-0 grid-cols-[minmax(0,1fr)] gap-3 data-[size=default]:max-w-[calc(100%-1rem)] data-[size=default]:sm:max-w-5xl [&_[data-slot=alert-dialog-description]]:text-pretty [&_[data-slot=alert-dialog-footer]]:flex-row [&_[data-slot=alert-dialog-footer]]:justify-end'
        title={child.name + ' · ' + t('Model access and pricing')}
        desc={
          pending
            ? t(
                'Waiting for the distributor to respond. Current prices stay active.'
              )
            : child.pricing_by_model
              ? t(
                  'Enable a model to quote it at cost. Enter 85 for 85% of list price.'
                )
              : t(
                  'Clear a rate to use the default. The placeholder shows the inherited rate.'
                )
        }
        confirmText={
          pending
            ? t('Close')
            : t('Save') + ' (' + formatNumber(changed.length) + ')'
        }
        isLoading={saving}
        disabled={
          !pending && (!changed.length || !!invalid.length || review.blocked)
        }
        handleConfirm={() =>
          pending ? props.close() : disabled.length ? setClosing(true) : save()
        }
      >
        {pending && (
          <Changes
            rates={child.rates}
            pending={pending}
            byModel={child.pricing_by_model}
          />
        )}
        <div className='flex flex-wrap items-center gap-2'>
          <Input
            className='min-w-32 flex-1'
            aria-label={t('Search models')}
            placeholder={t('Search models')}
            value={filter}
            onChange={(e) => setFilter(e.target.value)}
          />
          {rows.some((r) => r.parts.length > 0) && (
            <SourceFilter value={source} change={setSource} />
          )}
          <div className='flex flex-wrap gap-1'>
            {filters
              .filter((f) =>
                f.key === 'pending'
                  ? f.items.length
                  : f.key === 'changes'
                    ? !pending
                    : f.key === 'all' || child.pricing_by_model
              )
              .map((f) => (
                <Button
                  key={f.key}
                  size='sm'
                  aria-pressed={view === f.key}
                  variant={view === f.key ? 'secondary' : 'ghost'}
                  onClick={() => setView(f.key)}
                >
                  {f.label} {formatNumber(f.items.length)}
                </Button>
              ))}
          </div>
        </div>
        {!pending && (
          <div className='bg-muted/40 flex flex-wrap items-center gap-2 rounded-lg p-2 text-xs'>
            <Button
              size='sm'
              variant='outline'
              disabled={!visible.length}
              onClick={() => setSelected(new Set(visible.map((r) => r.name)))}
            >
              {t('Select all')} ({formatNumber(visible.length)})
            </Button>
            {selected.size > 0 ? (
              <>
                <Button
                  variant='ghost'
                  size='sm'
                  onClick={() => setSelected(new Set())}
                >
                  {t('Clear selection')} ({formatNumber(targets.length)}/
                  {formatNumber(selected.size)})
                </Button>
                <Button
                  size='sm'
                  disabled={!targets.length}
                  onClick={() => apply((r) => String(r.floor))}
                >
                  {t('Set at cost')}
                </Button>
                <div className='flex items-center gap-1'>
                  <Input
                    className='w-14'
                    aria-label={t('Add percentage points')}
                    inputMode='numeric'
                    value={points}
                    onChange={(e) => setPoints(e.target.value)}
                  />
                  <Button
                    size='sm'
                    variant='outline'
                    disabled={
                      !targets.length ||
                      !rate.safeParse(points).success ||
                      targets.some((r) => r.floor + Number(points) > 200)
                    }
                    onClick={() =>
                      apply((r) => String(r.floor + Number(points)))
                    }
                  >
                    {t('Add points to cost')}
                  </Button>
                </div>
                <div className='flex items-center gap-1'>
                  <DistributorRateInput
                    className='w-20'
                    aria-label={t('Purchase rate (%)')}
                    value={bulk}
                    placeholder='85'
                    onChange={(e) => setBulk(e.target.value)}
                  />
                  <Button
                    size='sm'
                    variant='outline'
                    disabled={!targets.length || !rate.safeParse(bulk).success}
                    onClick={() => apply(() => bulk)}
                  >
                    {t('Set fixed rate')}
                  </Button>
                </div>
                <Button
                  size='sm'
                  variant='ghost'
                  disabled={!targets.length}
                  onClick={() =>
                    apply(() => (child.pricing_by_model ? null : ''))
                  }
                >
                  {child.pricing_by_model
                    ? t('Disable selected')
                    : t('Use default')}
                </Button>
                <p className='text-muted-foreground w-full'>
                  {t(
                    'Only visible selections change. Setting prices enables models and keeps source overrides.'
                  )}
                </p>
              </>
            ) : (
              <span className='text-muted-foreground'>
                {t('Select models for bulk pricing or edit a row directly.')}
              </span>
            )}
          </div>
        )}
        <div className='max-h-[48dvh] min-h-36 overflow-y-auto rounded-lg border text-sm'>
          <div className='bg-muted sticky top-0 z-10 hidden grid-cols-[1fr_7rem_8rem_8rem_8rem] items-center gap-3 px-3 py-2 text-xs font-medium md:grid'>
            <span>{t('Model')}</span>
            <span>{t('Access')}</span>
            <span>{t('My cost')}</span>
            <span>{t('Distributor price')}</span>
            <span>{t('Est. margin')}</span>
          </div>
          {!visible.length && (
            <p className='p-4'>
              {t('No models found')}{' '}
              <Button
                variant='link'
                onClick={() => {
                  setFilter('')
                  setSource('all')
                  setView('all')
                }}
              >
                {t('Clear filters')}
              </Button>
            </p>
          )}
          {visible.map((r) => (
            <PriceRow
              key={r.name}
              row={r}
              readOnly={!!pending || saving}
              update={update}
              selected={selected.has(r.name)}
              select={(checked) => {
                const next = new Set(selected)
                if (checked) next.add(r.name)
                else next.delete(r.name)
                setSelected(next)
              }}
            />
          ))}
        </div>
        {review.review}
        {invalid.length ? (
          <p
            role='alert'
            className='text-destructive max-h-20 overflow-auto text-xs break-all'
          >
            <Button
              size='sm'
              variant='link'
              onClick={() => {
                setFilter('')
                setSource('all')
                setView('changes')
              }}
            >
              {t('Review changes')}
            </Button>{' '}
            · {invalid.map((r) => r.name).join(', ')}
          </p>
        ) : (
          !pending && (
            <div className='text-muted-foreground flex flex-wrap gap-3 text-xs'>
              {changed.length > 0 && (
                <strong>
                  {t('Effective now')} {formatNumber(immediate)} ·{' '}
                  {t('Requires acceptance')} {formatNumber(approvals)} ·{' '}
                  {t('Disable')} {formatNumber(disabled.length)}
                </strong>
              )}
              {t(
                'Increases require acceptance. Reductions apply to new requests immediately.'
              )}
            </div>
          )
        )}
      </ConfirmDialog>
      {closing && (
        <ConfirmDialog
          open
          onOpenChange={setClosing}
          title={t('Disable models')}
          desc={t(
            'Once disabled, these models cannot be used for new requests.'
          )}
          destructive
          confirmText={t('Save')}
          isLoading={saving}
          handleConfirm={save}
        >
          <ul className='max-h-56 overflow-auto break-all'>
            {disabled.map((r) => (
              <li key={r.name}>
                {r.name} ·{' '}
                {r.approvals ? t('Requires acceptance') : t('Effective now')}
              </li>
            ))}
          </ul>
        </ConfirmDialog>
      )}
    </>
  )
}

function PriceRow({
  row: r,
  readOnly,
  selected,
  select,
  update,
}: {
  row: ReturnType<typeof modelQuote>
  readOnly: boolean
  selected: boolean
  select: (checked: boolean) => void
  update: (key: string, value: string | null) => void
}) {
  const { t } = useTranslation()
  const overrides = r.parts.some((p) => p.value)
  return (
    <div className={r.dirty ? 'bg-primary/5 border-t' : 'border-t'}>
      <div className='grid grid-cols-3 items-center gap-3 p-3 md:grid-cols-[1fr_7rem_8rem_8rem_8rem]'>
        <label className='col-span-2 flex min-w-0 items-center gap-2 md:col-span-1'>
          {!readOnly && (
            <Checkbox checked={selected} onCheckedChange={select} />
          )}
          <span className='min-w-0 font-medium [overflow-wrap:anywhere]'>
            {r.name}
            {r.parts.length > 0 && (
              <span className='block'>
                <SourceTags sources={r.sources} />
              </span>
            )}
          </span>
        </label>
        <div className='flex items-center justify-end gap-2 text-xs md:justify-start'>
          {r.byModel && !readOnly && (
            <Switch
              aria-label={t('Access') + ' ' + r.name}
              checked={r.enabled}
              onCheckedChange={(on) =>
                update(
                  r.name,
                  on
                    ? r.wasEnabled
                      ? percentInput(r.current)
                      : String(r.floor)
                    : null
                )
              }
            />
          )}
          {r.enabled ? t('Enabled') : t('Disabled')}
        </div>
        <div>
          <span className='text-muted-foreground block text-xs md:hidden'>
            {t('My cost')}
          </span>
          {formatPercent(r.cost * 100)}
        </div>
        <div>
          <span className='text-muted-foreground block text-xs md:hidden'>
            {t('Distributor price')}
          </span>
          {!r.enabled ? (
            '—'
          ) : readOnly ? (
            formatPercent(r.current * 100)
          ) : (
            <DistributorRateInput
              aria-label={r.name + ' %'}
              aria-invalid={r.invalid || r.below}
              value={r.input}
              placeholder={r.byModel ? '' : percentInput(r.fallback)}
              onChange={(e) => update(r.name, e.target.value)}
            />
          )}
          {r.dirty && r.wasEnabled && (
            <span className='text-muted-foreground text-xs'>
              {t('Current')} {formatPercent(r.current * 100)}
            </span>
          )}
        </div>
        <div>
          <span className='text-muted-foreground block text-xs md:hidden'>
            {t('Est. margin')}
          </span>
          {!r.enabled || r.invalid ? (
            '—'
          ) : (
            <span
              className={
                r.below
                  ? 'text-destructive'
                  : r.margin === 0
                    ? 'text-amber-700 dark:text-amber-400'
                    : 'text-emerald-700 dark:text-emerald-400'
              }
            >
              {r.margin === 0 ? t('At cost') : formatPercent(r.margin)}
            </span>
          )}
          {r.approvals > 0 && (
            <Badge variant='outline'>{t('Requires acceptance')}</Badge>
          )}
        </div>
      </div>
      {r.enabled && r.parts.length > 0 && (
        <details className='px-3 pb-2 text-xs'>
          <summary className='text-muted-foreground cursor-pointer'>
            {t('Source pricing')} · {overrides ? t('Custom') : t('Use default')}{' '}
            · {t('Highest cost and lowest margin shown')}
          </summary>
          {r.parts.map((p) => (
            <div
              key={p.key}
              className='mt-2 flex flex-wrap items-center justify-end gap-3'
            >
              <span className='mr-auto'>
                <SourceTags sources={[p.source]} />
              </span>
              {t('My cost')} {formatPercent(p.cost * 100)}
              {readOnly ? (
                formatPercent(p.current * 100)
              ) : (
                <DistributorRateInput
                  className='w-24'
                  aria-label={p.key + ' %'}
                  value={p.value}
                  placeholder={
                    Number.isFinite(r.next) ? percentInput(r.next) : ''
                  }
                  aria-invalid={p.price < p.cost}
                  onChange={(e) => update(p.key, e.target.value)}
                />
              )}
              {!readOnly && p.value && (
                <Button
                  size='sm'
                  variant='ghost'
                  onClick={() => update(p.key, '')}
                >
                  {t('Use default')}
                </Button>
              )}
            </div>
          ))}
        </details>
      )}
      {(r.invalid || r.below) && (
        <p role='alert' className='text-destructive px-3 pb-2 text-xs'>
          {r.invalid
            ? t('Enter a whole percentage from 1 to 200')
            : !r.enabled
              ? t('The default rate is below cost. Withdrawal is unavailable.')
              : t('Below my cost') +
                ' · ' +
                t('Minimum') +
                ' ' +
                formatPercent(r.floor)}{' '}
          {r.parts
            .filter((p) => p.price < p.cost)
            .map((p) => (
              <span key={p.key}>
                <SourceTags sources={[p.source]} /> ≥{' '}
                {formatPercent(p.cost * 100)}
              </span>
            ))}
        </p>
      )}
    </div>
  )
}
