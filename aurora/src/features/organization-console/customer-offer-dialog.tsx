/*
Reseller → customer "Models & pricing": which models the customer may call
(a subset of the reseller's offerable catalog; empty = everything in it) and the
per-series retail discount, edited together because they are one invariant —
no model the customer can call may be resold below the reseller's wholesale.
Each discount row shows its floor live, computed against the models selected
above (the whole catalog when nothing is selected). Saved as one atomic offer.
Model names only — no channel/upstream information is ever exposed here.
*/
import { useEffect, useMemo, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Loader2, Plus, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { modelMatchesToken } from '@/lib/model-match'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  CustomOrgModelLimitFields,
  draftToLimit,
  emptyLimitDraft,
  formatLimitBadges,
  isDraftValid,
  limitToDraft,
  type OrgModelLimit,
  type OrgModelLimitDraft,
} from '@/components/custom-org-model-limit-fields'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { ratioForModel } from '@/components/model-ratio-rows'
import { usePricingData } from '@/features/pricing/hooks'
import {
  getCustomerModels,
  getCustomerPricing,
  getResellerSelf,
  setCustomerOffer,
} from './api'
import type { ResellerCustomer } from './types'

type Row = { token: string; ratio: string }

// The vendor filter's two values that are not a vendor's name.
const ANY_VENDOR = '__any__'
const NO_VENDOR = '__none__'

export function CustomerOfferDialog(props: {
  customer: ResellerCustomer | null
  onClose: () => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const customer = props.customer
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [filter, setFilter] = useState('')
  const [vendor, setVendor] = useState(ANY_VENDOR)
  const [rows, setRows] = useState<Row[]>([])
  const [limitInputs, setLimitInputs] = useState<
    Record<string, OrgModelLimitDraft>
  >({})
  const [expandedLimitModel, setExpandedLimitModel] = useState<string | null>(
    null
  )
  const [loadedId, setLoadedId] = useState<number | null>(null)

  const modelsQuery = useQuery({
    queryKey: ['customer-models', customer?.org.id],
    queryFn: () => getCustomerModels(customer!.org.id),
    enabled: !!customer,
  })
  const pricingQuery = useQuery({
    queryKey: ['customer-pricing', customer?.org.id],
    queryFn: () => getCustomerPricing(customer!.org.id),
    enabled: !!customer,
  })
  // The reseller's own per-model wholesale: the cost side of every floor.
  const { data: self } = useQuery({
    queryKey: ['reseller-self'],
    queryFn: getResellerSelf,
    staleTime: 60_000,
  })
  const wholesale = self?.wholesale_ratios ?? {}
  const hasWholesale = Object.keys(wholesale).length > 0

  // Seed both editors from the server once per opened customer.
  if (
    customer &&
    modelsQuery.data &&
    pricingQuery.data &&
    loadedId !== customer.org.id
  ) {
    setLoadedId(customer.org.id)
    // A saved model that has left the catalog cannot be shown, unchecked or
    // saved again (the server rejects the whole offer), so it is not selected.
    const assignable = new Set(modelsQuery.data.catalog)
    setSelected(
      new Set(modelsQuery.data.allowed.filter((m) => assignable.has(m)))
    )
    const nextLimits: Record<string, OrgModelLimitDraft> = {}
    for (const [m, lim] of Object.entries(
      modelsQuery.data.model_limits ?? {}
    )) {
      nextLimits[m] = limitToDraft(lim)
    }
    setLimitInputs(nextLimits)
    setExpandedLimitModel(null)
    setFilter('')
    setVendor(ANY_VENDOR)
    const seeded = Object.entries(pricingQuery.data).map(([token, ratio]) => ({
      token,
      ratio: String(ratio),
    }))
    setRows(seeded.length ? seeded : [{ token: '', ratio: '' }])
  }

  const catalog = modelsQuery.data?.catalog ?? []
  // Which vendor makes each model, from the public price list. A model the
  // list does not name a vendor for is filed under "Other".
  const pricing = usePricingData(!!customer)
  const vendorOf = useMemo(
    () =>
      new Map(
        pricing.models.map((m) => [m.model_name, m.vendor_name ?? NO_VENDOR])
      ),
    [pricing.models]
  )
  const vendorOfModel = (m: string) => vendorOf.get(m) ?? NO_VENDOR
  const vendors = [...new Set(catalog.map(vendorOfModel))]
    .filter((name) => name !== NO_VENDOR)
    .sort((a, b) => a.localeCompare(b))
  const hasUnnamed = catalog.some((m) => vendorOfModel(m) === NO_VENDOR)
  const offerable = modelsQuery.data?.offerable ?? []
  // Saved for this customer but no longer in the catalog: dropped on save.
  const noLongerAssignable = (modelsQuery.data?.allowed ?? []).filter(
    (m) => !catalog.includes(m)
  )
  // Which platform token admits a catalog model: exact name, else the longest
  // matching prefix. Makes prefix-driven inclusion visible in the list.
  const admittedBy = (m: string): string => {
    const lower = m.toLowerCase()
    let best = ''
    for (const tk of offerable) {
      const t0 = tk.trim().toLowerCase()
      if (!t0) continue
      if (t0 === lower) return tk
      if (lower.startsWith(t0) && t0.length > best.length) best = tk
    }
    return best
  }
  // What this customer will actually be able to call after saving: the
  // selection, or the whole catalog when nothing is selected (= unrestricted).
  const callable =
    selected.size > 0 ? catalog.filter((m) => selected.has(m)) : catalog

  // Floor of a series = the HIGHEST wholesale among the callable models it
  // covers (exact or prefix — the request-time rule). Mirrors the server's
  // validateCustomerOffer, which stays authoritative on save.
  const floorFor = (token: string) => {
    const want = token.trim().toLowerCase()
    let floor = 0
    let drivenBy = ''
    let matched = 0
    for (const m of callable) {
      if (!modelMatchesToken(want, m)) continue
      matched++
      const r = ratioForModel(m, wholesale)
      if (matched === 1 || r > floor) {
        floor = r
        drivenBy = m
      }
    }
    // Nothing callable matches: inert today, but it would go live if the
    // customer's models grew, so fall back to judging the token itself.
    if (matched === 0)
      return { floor: ratioForModel(want, wholesale), drivenBy: '', matched }
    return { floor, drivenBy, matched }
  }
  const twoDecimals = (s: string) => /^\d+(\.\d{1,2})?$/.test(s.trim())
  const rowValid = (r: Row) => {
    const ratio = Number(r.ratio)
    return (
      twoDecimals(r.ratio) &&
      ratio > 0 &&
      ratio <= 2 &&
      ratio >= floorFor(r.token).floor
    )
  }
  const rowError = (r: Row): string => {
    if (!r.token.trim()) return ''
    if (!r.ratio.trim()) return '' // blank ratio = no discount
    const ratio = Number(r.ratio)
    if (!twoDecimals(r.ratio) || ratio <= 0 || ratio > 2)
      return t('Ratio must be within (0, 2].')
    const { floor, drivenBy, matched } = floorFor(r.token)
    if (ratio < floor)
      return matched > 0
        ? t(
            'Must be ≥ {{floor}} — the wholesale ratio of {{model}} ({{count}} matching models this customer can call)',
            {
              floor: floor.toFixed(2),
              model: drivenBy,
              count: matched,
            }
          )
        : t(
            'Must be ≥ {{floor}} — no model this customer can call matches this series, so the entry itself is checked',
            {
              floor: floor.toFixed(2),
            }
          )
    return ''
  }
  const limitsInvalid = Object.values(limitInputs).some((d) => !isDraftValid(d))
  const invalid =
    limitsInvalid ||
    rows.some((r) => r.token.trim() && r.ratio.trim() && !rowValid(r))

  // Pricing rows follow the model selection: a newly checked model gets a
  // row with a blank ratio (= no discount) unless an existing row already
  // covers it (exact name or a series prefix the reseller typed); unchecking
  // drops that model's row while its ratio is still blank.
  const selectedKey = [...selected].sort().join('\n')
  const prevSelected = useRef<Set<string>>(new Set())
  useEffect(() => {
    if (loadedId !== customer?.org.id) return
    const now = selected
    const gone = [...prevSelected.current].filter((m) => !now.has(m))
    prevSelected.current = new Set(now)
    setRows((prev) => {
      let next = prev.filter(
        (r) => !(gone.includes(r.token.trim()) && r.ratio.trim() === '')
      )
      for (const m of now) {
        const covered = next.some(
          (r) =>
            r.token.trim() && modelMatchesToken(r.token.trim().toLowerCase(), m)
        )
        if (!covered) next.push({ token: m, ratio: '' })
      }
      if (next.length > 1)
        next = next.filter(
          (r) => r.token.trim() !== '' || r.ratio.trim() !== ''
        )
      return next.length ? next : [{ token: '', ratio: '' }]
    })
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [selectedKey, loadedId])

  const mutation = useMutation({
    mutationFn: () => {
      const discounts: Record<string, number> = {}
      for (const r of rows) {
        const token = r.token.trim().toLowerCase()
        if (token && rowValid(r)) discounts[token] = Number(r.ratio)
      }
      const modelLimits: Record<string, OrgModelLimit> = {}
      for (const [m, d] of Object.entries(limitInputs)) {
        if (!isDraftValid(d)) continue
        const lim = draftToLimit(d)
        if (lim) modelLimits[m] = lim
      }
      return setCustomerOffer(customer!.org.id, {
        models: [...selected],
        discounts,
        model_limits: modelLimits,
      })
    },
    onSuccess: () => {
      toast.success(t('Models and pricing saved'))
      queryClient.invalidateQueries({
        queryKey: ['customer-models', customer?.org.id],
      })
      queryClient.invalidateQueries({
        queryKey: ['customer-pricing', customer?.org.id],
      })
      queryClient.invalidateQueries({ queryKey: ['org-customer-usage'] })
      queryClient.invalidateQueries({ queryKey: ['org-customers'] })
      props.onClose()
    },
    onError: (e) => toast.error(e instanceof Error ? e.message : String(e)),
  })

  const keyword = filter.trim().toLowerCase()
  const shown = catalog.filter(
    (m) =>
      (keyword === '' || m.toLowerCase().includes(keyword)) &&
      (vendor === ANY_VENDOR || vendorOfModel(m) === vendor)
  )
  const toggle = (m: string) =>
    setSelected((prev) => {
      const next = new Set(prev)
      if (next.has(m)) next.delete(m)
      else next.add(m)
      return next
    })
  const update = (i: number, patch: Partial<Row>) =>
    setRows((prev) =>
      prev.map((r, idx) => (idx === i ? { ...r, ...patch } : r))
    )

  const loading = modelsQuery.isLoading || pricingQuery.isLoading

  return (
    <Dialog open={!!customer} onOpenChange={(o) => !o && props.onClose()}>
      <DialogContent className='max-h-[90vh] overflow-y-auto sm:max-w-2xl'>
        <DialogHeader>
          <DialogTitle>
            {t('Models & pricing')}
            {customer ? ` — ${customer.org.name}` : ''}
          </DialogTitle>
          <DialogDescription>
            {t(
              'Choose which models this customer can call, then set the discount per model series. The floors below follow your selection: a series may not be sold below the highest wholesale among the selected models it matches.'
            )}
          </DialogDescription>
        </DialogHeader>

        {loading ? (
          <div className='flex h-40 items-center justify-center'>
            <Loader2 className='text-muted-foreground h-5 w-5 animate-spin' />
          </div>
        ) : (
          <div className='flex flex-col gap-5'>
            {/* Models */}
            <section className='flex flex-col gap-2'>
              <div className='flex items-center justify-between gap-2'>
                <span className='text-sm font-medium'>
                  {t('Assignable models')}
                </span>
                <span className='text-muted-foreground text-xs'>
                  {selected.size === 0
                    ? t('Nothing selected = every model in the catalog')
                    : `${t('{{n}} selected', { n: selected.size })} · ${catalog.length} ${t('in catalog')}`}
                </span>
              </div>
              {noLongerAssignable.length > 0 && (
                <div className='rounded-md bg-amber-500/10 px-3 py-2 text-xs text-amber-700 ring-1 ring-amber-500/25 dark:text-amber-400'>
                  {t(
                    'No longer assignable, removed when you save: {{models}}',
                    {
                      models: noLongerAssignable.join(', '),
                    }
                  )}
                  {selected.size === 0 &&
                    ` ${t('Nothing is selected now, so saving opens every model in the catalog to this customer.')}`}
                </div>
              )}
              <div className='flex items-center justify-between gap-2'>
                <Input
                  value={filter}
                  onChange={(e) => setFilter(e.target.value)}
                  placeholder={t('Filter models')}
                  className='h-8'
                />
                {vendors.length > 1 && (
                  <NativeSelect
                    size='sm'
                    className='shrink-0'
                    aria-label={t('Vendor')}
                    value={vendor}
                    onChange={(e) => setVendor(e.target.value)}
                  >
                    <NativeSelectOption value={ANY_VENDOR}>
                      {t('All vendors')}
                    </NativeSelectOption>
                    {vendors.map((name) => (
                      <NativeSelectOption key={name} value={name}>
                        {name}
                      </NativeSelectOption>
                    ))}
                    {hasUnnamed && (
                      <NativeSelectOption value={NO_VENDOR}>
                        {t('Other')}
                      </NativeSelectOption>
                    )}
                  </NativeSelect>
                )}
                {/* Both act on the models listed below, so a vendor or a
                    search can be taken or dropped as a whole. */}
                <div className='flex gap-2 whitespace-nowrap'>
                  <Button
                    size='sm'
                    variant='ghost'
                    onClick={() =>
                      setSelected((prev) => new Set([...prev, ...shown]))
                    }
                  >
                    {t('All')}
                  </Button>
                  <Button
                    size='sm'
                    variant='ghost'
                    onClick={() =>
                      setSelected((prev) => {
                        const next = new Set(prev)
                        for (const m of shown) next.delete(m)
                        return next
                      })
                    }
                  >
                    {t('None')}
                  </Button>
                </div>
              </div>
              <div className='divide-border/60 max-h-[32vh] divide-y overflow-y-auto rounded-lg border'>
                {shown.length === 0 ? (
                  <p className='text-muted-foreground p-4 text-center text-sm'>
                    {catalog.length === 0
                      ? t('No models available in the catalog.')
                      : t('No models match the filter.')}
                  </p>
                ) : (
                  shown.map((m) => (
                    <label
                      key={m}
                      className='hover:bg-muted/30 flex cursor-pointer items-center gap-2 px-3 py-2 text-sm'
                    >
                      <input
                        type='checkbox'
                        checked={selected.has(m)}
                        onChange={() => toggle(m)}
                      />
                      <span className='truncate'>{m}</span>
                      {offerable.length > 0 &&
                        admittedBy(m) &&
                        admittedBy(m).toLowerCase() !== m.toLowerCase() && (
                          <span className='text-muted-foreground shrink-0 text-[10px]'>
                            {t('Offered via {{token}}', {
                              token: admittedBy(m),
                            })}
                          </span>
                        )}
                      <span className='text-muted-foreground ml-auto shrink-0 text-xs tabular-nums'>
                        {t('wholesale')}{' '}
                        {ratioForModel(m, wholesale).toFixed(2)}
                      </span>
                    </label>
                  ))
                )}
              </div>
            </section>

            {/* Pricing */}
            <section className='flex flex-col gap-2'>
              <span className='text-sm font-medium'>
                {t('Discount pricing')}
              </span>
              {hasWholesale && (
                <div className='rounded-md bg-amber-500/10 px-3 py-2 text-xs text-amber-700 ring-1 ring-amber-500/25 dark:text-amber-400'>
                  {t(
                    "Each series' ratio must be at least the highest wholesale ratio among the models this customer can call that it matches (exact name beats prefix)."
                  )}
                </div>
              )}
              <span className='text-muted-foreground text-xs'>
                {t(
                  'Checked models are listed here automatically; blank ratio = no discount. A model name can be edited into a series prefix (e.g. deepseek) to price the whole series.'
                )}
              </span>
              {offerable.length === 0 && (
                <span className='text-muted-foreground text-xs'>
                  {t(
                    'No offerable-model limit is set for you, so the whole group catalog is available.'
                  )}
                </span>
              )}
              <div className='text-muted-foreground flex gap-2 px-1 text-xs'>
                <span className='flex-1'>{t('Model series')}</span>
                <span className='w-28'>{t('Ratio (0-1)')}</span>
                <span className='w-8' />
              </div>
              {rows.map((r, i) => {
                const err = rowError(r)
                const fl = floorFor(r.token)
                return (
                  <div key={i} className='flex flex-col gap-1'>
                    <div className='flex items-center gap-2'>
                      <Input
                        className='min-w-0 flex-1'
                        placeholder='deepseek'
                        value={r.token}
                        onChange={(e) => update(i, { token: e.target.value })}
                      />
                      <Input
                        className='w-28'
                        type='number'
                        min={0}
                        max={1}
                        step='0.05'
                        placeholder={t('no discount')}
                        value={r.ratio}
                        onChange={(e) => update(i, { ratio: e.target.value })}
                        aria-invalid={err ? true : undefined}
                      />
                      <Button
                        size='icon'
                        variant='ghost'
                        className='h-8 w-8 shrink-0'
                        onClick={() =>
                          setRows((prev) => prev.filter((_, idx) => idx !== i))
                        }
                      >
                        <X className='h-4 w-4' />
                      </Button>
                    </div>
                    {r.token.trim() !== '' &&
                      (() => {
                        const tok = r.token.trim().toLowerCase()
                        const hits = callable.filter((m) =>
                          m.toLowerCase().includes(tok)
                        )
                        if (hits.length === 0) return null
                        return (
                          <div className='flex flex-wrap items-center gap-1 px-1'>
                            <span className='text-muted-foreground text-xs'>
                              {t('Matches {{count}} callable models', {
                                count: hits.length,
                              })}
                              :
                            </span>
                            {hits.slice(0, 8).map((m) => (
                              <button
                                key={m}
                                type='button'
                                className='bg-muted hover:bg-muted/70 rounded px-1.5 py-0.5 font-mono text-[11px]'
                                title={t('Use this exact model name')}
                                onClick={() => update(i, { token: m })}
                              >
                                {m}
                              </button>
                            ))}
                            {hits.length > 8 && (
                              <span className='text-muted-foreground text-xs'>
                                …
                              </span>
                            )}
                          </div>
                        )
                      })()}
                    {err && (
                      <span className='text-destructive px-1 text-xs'>
                        {r.token.trim()}: {err}
                      </span>
                    )}
                    {!err && r.token.trim() && (
                      <span className='text-muted-foreground px-1 text-xs'>
                        {fl.matched > 0
                          ? t(
                              'Floor {{floor}} (set by {{model}}; {{count}} matching models this customer can call)',
                              {
                                floor: fl.floor.toFixed(2),
                                model: fl.drivenBy,
                                count: fl.matched,
                              }
                            )
                          : t(
                              'No model this customer can call matches this series yet.'
                            )}
                      </span>
                    )}
                  </div>
                )
              })}
              <Button
                size='sm'
                variant='outline'
                className='gap-1.5 self-start'
                onClick={() =>
                  setRows((prev) => [...prev, { token: '', ratio: '' }])
                }
              >
                <Plus className='h-3.5 w-3.5' />
                {t('Add series')}
              </Button>
            </section>

            {/* Per-model spend, concurrency & rate limits */}
            <section className='flex flex-col gap-2'>
              <div className='flex items-center justify-between gap-2'>
                <span className='text-sm font-medium'>
                  {t('Per-model spend, concurrency & rate limits')}
                </span>
                <span className='text-muted-foreground text-xs'>
                  {t('Blank = unlimited')}
                </span>
              </div>
              <div className='max-h-56 divide-y overflow-y-auto rounded-md border'>
                {(selected.size > 0 ? [...selected] : catalog).map((m) => {
                  const d = limitInputs[m] ?? emptyLimitDraft()
                  const badges = formatLimitBadges(d, t)
                  const cap = modelsQuery.data?.reseller_model_limits?.[m]
                  const isOpen = expandedLimitModel === m
                  return (
                    <div key={m} className='flex flex-col gap-2 p-2'>
                      <div className='flex flex-wrap items-center justify-between gap-2'>
                        <div className='flex min-w-0 flex-wrap items-center gap-1.5'>
                          <span className='font-mono text-xs font-medium break-all'>
                            {m}
                          </span>
                          {badges.map((b) => (
                            <Badge
                              key={b}
                              variant='secondary'
                              className='text-[10px]'
                            >
                              {b}
                            </Badge>
                          ))}
                        </div>
                        <Button
                          type='button'
                          size='xs'
                          variant={isOpen ? 'default' : 'outline'}
                          onClick={() =>
                            setExpandedLimitModel((cur) =>
                              cur === m ? null : m
                            )
                          }
                        >
                          {t('Limits')}
                        </Button>
                      </div>
                      {isOpen && (
                        <CustomOrgModelLimitFields
                          value={d}
                          cap={cap}
                          onChange={(next) =>
                            setLimitInputs((prev) => ({ ...prev, [m]: next }))
                          }
                        />
                      )}
                    </div>
                  )
                })}
              </div>
            </section>
          </div>
        )}

        <DialogFooter className='gap-2'>
          <Button
            variant='outline'
            onClick={props.onClose}
            disabled={mutation.isPending}
          >
            {t('Cancel')}
          </Button>
          <Button
            onClick={() => mutation.mutate()}
            disabled={invalid || loading || mutation.isPending}
            className='gap-1.5'
          >
            {mutation.isPending && <Loader2 className='h-4 w-4 animate-spin' />}
            {t('Save')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
