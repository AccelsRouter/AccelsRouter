/*
Reseller → customer "Models & pricing": which models the customer may call
(a subset of the reseller's offerable catalog; empty = everything in it) and the
per-model retail ratio and limits, styled consistently with the admin's
ResellerModelPicker (inline per-model ratio & limits, vendor/selection filters,
and bulk ratio apply). Model names only — no channel/upstream information is
ever exposed here.
*/
import { useCallback, useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Loader2, Search, Sparkles } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { modelMatchesToken } from '@/lib/model-match'
import { ratioForModel } from '@/lib/wholesale-ratio'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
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
import { EmptyState } from '@/components/empty-state'
import { LoadingState } from '@/components/loading-state'
import {
  ModelPricingSheetActions,
  type ModelPricingSheetRow,
  type SheetImportMode,
  type ValidatedSheetRow,
} from '@/components/model-pricing-sheet-dialog'
import { usePricingData } from '@/features/pricing/hooks'
import {
  getCustomerModels,
  getCustomerPricing,
  getResellerSelf,
  setCustomerOffer,
} from './api'
import type { ResellerCustomer } from './types'

const ANY_VENDOR = '__any__'
const NO_VENDOR = '__none__'
type SelectionFilter = 'ALL' | 'SELECTED' | 'UNSELECTED'

const twoDecimals = (s: string) => /^\d+(\.\d{1,2})?$/.test(s.trim())

function seededRatioForModel(
  model: string,
  saved: Record<string, number>
): string {
  if (saved[model] != null) return String(saved[model])
  const lower = model.toLowerCase()
  let best = ''
  let bestVal: number | undefined
  for (const [token, val] of Object.entries(saved)) {
    const t = token.trim().toLowerCase()
    if (!t) continue
    if (t === lower) return String(val)
    if (modelMatchesToken(t, model) && t.length > best.length) {
      best = t
      bestVal = val
    }
  }
  return bestVal != null ? String(bestVal) : ''
}

export function CustomerOfferDialog(props: {
  customer: ResellerCustomer | null
  onClose: () => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const customer = props.customer
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [ratioInputs, setRatioInputs] = useState<Record<string, string>>({})
  const [limitInputs, setLimitInputs] = useState<
    Record<string, OrgModelLimitDraft>
  >({})
  const [expandedLimitModel, setExpandedLimitModel] = useState<string | null>(
    null
  )
  const [search, setSearch] = useState('')
  const [vendor, setVendor] = useState(ANY_VENDOR)
  const [selectionFilter, setSelectionFilter] = useState<SelectionFilter>('ALL')
  const [bulkRatio, setBulkRatio] = useState('')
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
  const { data: self } = useQuery({
    queryKey: ['reseller-self'],
    queryFn: getResellerSelf,
    staleTime: 60_000,
  })
  const wholesale =
    modelsQuery.data?.retail_floors ?? self?.wholesale_ratios ?? {}

  if (!customer && loadedId !== null) {
    setLoadedId(null)
  }

  if (
    customer &&
    modelsQuery.data &&
    pricingQuery.data &&
    loadedId !== customer.org.id
  ) {
    setLoadedId(customer.org.id)
    const assignable = new Set(modelsQuery.data.catalog)
    setSelected(
      new Set(modelsQuery.data.allowed.filter((m) => assignable.has(m)))
    )
    const nextRatios: Record<string, string> = {}
    for (const m of modelsQuery.data.catalog) {
      const r = seededRatioForModel(m, pricingQuery.data)
      if (r !== '') nextRatios[m] = r
    }
    setRatioInputs(nextRatios)
    const nextLimits: Record<string, OrgModelLimitDraft> = {}
    for (const [m, lim] of Object.entries(
      modelsQuery.data.model_limits ?? {}
    )) {
      nextLimits[m] = limitToDraft(lim)
    }
    setLimitInputs(nextLimits)
    setExpandedLimitModel(null)
    setSearch('')
    setVendor(ANY_VENDOR)
    setSelectionFilter('ALL')
    setBulkRatio('')
  }

  const catalog = useMemo(
    () => modelsQuery.data?.catalog ?? [],
    [modelsQuery.data?.catalog]
  )
  const pricing = usePricingData(!!customer)
  const vendorOf = useMemo(
    () =>
      new Map(
        pricing.models.map((m) => [m.model_name, m.vendor_name ?? NO_VENDOR])
      ),
    [pricing.models]
  )
  const vendorOfModel = useCallback(
    (m: string) => vendorOf.get(m) ?? NO_VENDOR,
    [vendorOf]
  )
  const vendors = useMemo(
    () =>
      [...new Set(catalog.map(vendorOfModel))]
        .filter((name) => name !== NO_VENDOR)
        .sort((a, b) => a.localeCompare(b)),
    [catalog, vendorOfModel]
  )
  const hasUnnamed = useMemo(
    () => catalog.some((m) => vendorOfModel(m) === NO_VENDOR),
    [catalog, vendorOfModel]
  )
  const noLongerAssignable = (modelsQuery.data?.allowed ?? []).filter(
    (m) => !catalog.includes(m)
  )

  const isModelActive = (m: string) => selected.size === 0 || selected.has(m)

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase()
    return catalog.filter((m) => {
      if (q && !m.toLowerCase().includes(q)) return false
      if (vendor !== ANY_VENDOR && vendorOfModel(m) !== vendor) return false
      if (selectionFilter === 'SELECTED' && !selected.has(m)) return false
      if (selectionFilter === 'UNSELECTED' && selected.has(m)) return false
      return true
    })
  }, [catalog, search, vendor, selectionFilter, selected, vendorOfModel])

  const ratioValidFor = (m: string, raw: string) => {
    if (!raw.trim()) return ratioForModel(m, wholesale) <= 1
    const num = Number(raw)
    const floor = ratioForModel(m, wholesale)
    return twoDecimals(raw) && num > 0 && num <= 2 && num >= floor
  }

  const limitsInvalid = Object.entries(limitInputs).some(
    ([m, d]) => isModelActive(m) && !isDraftValid(d)
  )
  const ratiosInvalid = catalog.some(
    (m) => isModelActive(m) && !ratioValidFor(m, ratioInputs[m] ?? '')
  )
  const invalid = limitsInvalid || ratiosInvalid

  const toggle = (m: string, checked: boolean) => {
    setSelected((prev) => {
      const next = new Set(prev)
      if (checked) next.add(m)
      else next.delete(m)
      return next
    })
  }

  const selectAllFiltered = () => {
    setSelected((prev) => {
      const next = new Set(prev)
      for (const m of filtered) next.add(m)
      return next
    })
  }

  const clearFiltered = () => {
    const drop = new Set(filtered)
    setSelected((prev) => new Set([...prev].filter((m) => !drop.has(m))))
  }

  const applyBulkRatio = () => {
    const v = bulkRatio.trim()
    const num = Number(v)
    if (!twoDecimals(v) || num <= 0 || num > 2) return
    setRatioInputs((prev) => {
      const next = { ...prev }
      for (const m of filtered) {
        if (isModelActive(m)) next[m] = v
      }
      return next
    })
  }

  const mutation = useMutation({
    mutationFn: () => {
      const discounts: Record<string, number> = {}
      for (const m of catalog) {
        if (!isModelActive(m)) continue
        const raw = (ratioInputs[m] ?? '').trim()
        if (raw && ratioValidFor(m, raw)) {
          discounts[m.toLowerCase()] = Number(raw)
        }
      }
      const modelLimits: Record<string, OrgModelLimit> = {}
      for (const [m, d] of Object.entries(limitInputs)) {
        if (!isModelActive(m) || !isDraftValid(d)) continue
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

  const loading = modelsQuery.isLoading || pricingQuery.isLoading
  const bulkRatioInvalid =
    bulkRatio.trim() !== '' &&
    (!twoDecimals(bulkRatio) || Number(bulkRatio) <= 0 || Number(bulkRatio) > 2)

  return (
    <Dialog
      open={!!customer}
      onOpenChange={(open) => {
        if (!open) props.onClose()
      }}
    >
      <DialogContent className='flex max-h-[88vh] w-[95vw] flex-col overflow-hidden sm:max-w-4xl'>
        <DialogHeader>
          <DialogTitle>{t('Models and pricing')}</DialogTitle>
          <DialogDescription>{customer?.org.name}</DialogDescription>
        </DialogHeader>

        {loading ? (
          <LoadingState message={t('Loading...')} />
        ) : (
          <div className='flex min-h-0 flex-1 flex-col gap-3'>
            {noLongerAssignable.length > 0 && (
              <p className='text-muted-foreground rounded-md border border-amber-500/40 bg-amber-500/10 px-2.5 py-1.5 text-xs'>
                {t(
                  'Removed from your catalog and dropped on save: {{models}}',
                  {
                    models: noLongerAssignable.join(', '),
                  }
                )}
              </p>
            )}

            <div className='bg-muted/30 flex flex-col gap-2 rounded-md border p-2.5'>
              <div className='flex flex-wrap items-center gap-2'>
                <div className='relative min-w-48 flex-1'>
                  <Search className='text-muted-foreground absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2' />
                  <Input
                    value={search}
                    onChange={(e) => setSearch(e.target.value)}
                    placeholder={t('Search models...')}
                    className='h-8 pl-8 text-xs'
                  />
                </div>
                {(vendors.length > 1 ||
                  (vendors.length === 1 && hasUnnamed)) && (
                  <select
                    value={vendor}
                    onChange={(e) => setVendor(e.target.value)}
                    className='bg-background h-8 rounded-md border px-2 text-xs'
                  >
                    <option value={ANY_VENDOR}>{t('All vendors')}</option>
                    {vendors.map((v) => (
                      <option key={v} value={v}>
                        {v}
                      </option>
                    ))}
                    {hasUnnamed && (
                      <option value={NO_VENDOR}>{t('Other')}</option>
                    )}
                  </select>
                )}
                <select
                  value={selectionFilter}
                  onChange={(e) =>
                    setSelectionFilter(e.target.value as SelectionFilter)
                  }
                  className='bg-background h-8 rounded-md border px-2 text-xs'
                >
                  <option value='ALL'>
                    {t('All ({{n}})', { n: catalog.length })}
                  </option>
                  <option value='SELECTED'>
                    {t('Selected ({{n}})', { n: selected.size })}
                  </option>
                  <option value='UNSELECTED'>
                    {t('Unselected ({{n}})', {
                      n: catalog.length - selected.size,
                    })}
                  </option>
                </select>
                <div className='flex items-center gap-1'>
                  <Button
                    type='button'
                    size='xs'
                    variant='outline'
                    onClick={selectAllFiltered}
                    disabled={filtered.length === 0}
                  >
                    {t('Select all')}
                  </Button>
                  <Button
                    type='button'
                    size='xs'
                    variant='outline'
                    onClick={clearFiltered}
                    disabled={filtered.length === 0}
                  >
                    {t('Clear')}
                  </Button>
                </div>
              </div>

              <div className='flex flex-wrap items-center gap-2 border-t pt-2 text-xs'>
                <Sparkles className='text-muted-foreground h-3.5 w-3.5' />
                <span className='text-muted-foreground'>
                  {t('Bulk retail ratio (0, 2]:')}
                </span>
                <Input
                  value={bulkRatio}
                  onChange={(e) => setBulkRatio(e.target.value)}
                  placeholder='0.85'
                  className={`h-7 w-20 text-xs tabular-nums ${
                    bulkRatioInvalid ? 'border-destructive' : ''
                  }`}
                />
                <Button
                  type='button'
                  size='xs'
                  variant='secondary'
                  onClick={applyBulkRatio}
                  disabled={!bulkRatio.trim() || bulkRatioInvalid}
                >
                  {t('Apply')}
                </Button>
                <ModelPricingSheetActions
                  scope='reseller'
                  catalog={catalog}
                  floorForModel={(m) => ratioForModel(m, wholesale)}
                  currentRows={catalog
                    .filter((m) => isModelActive(m))
                    .map((m): ModelPricingSheetRow => {
                      const lim = limitInputs[m]
                      return {
                        model_name: m,
                        ratio: ratioInputs[m] ?? '',
                        daily_spend_usd: lim?.dailyUsd ?? '',
                        monthly_spend_usd: lim?.monthlyUsd ?? '',
                        max_concurrency: lim?.concurrency ?? '',
                        rpm: lim?.rpm ?? '',
                        tpm: lim?.tpm ?? '',
                      }
                    })}
                  onApply={(
                    rows: ValidatedSheetRow[],
                    mode: SheetImportMode
                  ) => {
                    setSelected((prev) => {
                      const next =
                        mode === 'replace' ? new Set<string>() : new Set(prev)
                      for (const r of rows) next.add(r.modelName)
                      return next
                    })
                    setRatioInputs((prev) => {
                      const next = mode === 'replace' ? {} : { ...prev }
                      for (const r of rows) {
                        if (r.ratio) next[r.modelName] = r.ratio
                        else delete next[r.modelName]
                      }
                      return next
                    })
                    setLimitInputs((prev) => {
                      const next = mode === 'replace' ? {} : { ...prev }
                      for (const r of rows) {
                        if (r.hasLimit) next[r.modelName] = r.limit
                      }
                      return next
                    })
                  }}
                />
                <span className='text-muted-foreground ml-auto text-[11px]'>
                  {selected.size === 0
                    ? t('None checked = all {{n}} models allowed', {
                        n: catalog.length,
                      })
                    : t('{{n}} models selected', { n: selected.size })}
                </span>
              </div>
            </div>

            <div className='min-h-0 flex-1 overflow-y-auto rounded-md border'>
              {filtered.length === 0 ? (
                <div className='p-6'>
                  <EmptyState
                    title={t('No matching models')}
                    description={t(
                      'No models in your catalog match the current filter.'
                    )}
                  />
                </div>
              ) : (
                <div className='divide-y'>
                  {filtered.map((m) => {
                    const isSelected = selected.has(m)
                    const active = isModelActive(m)
                    const rawRatio = ratioInputs[m] ?? ''
                    const ratioNum = Number(rawRatio)
                    const floor = ratioForModel(m, wholesale)
                    const ratioInvalid =
                      rawRatio.trim() !== '' &&
                      (!twoDecimals(rawRatio) || ratioNum <= 0 || ratioNum > 2)
                    const belowFloor =
                      rawRatio.trim() !== '' &&
                      !ratioInvalid &&
                      ratioNum < floor
                    const isMarkup =
                      rawRatio.trim() !== '' &&
                      !ratioInvalid &&
                      !belowFloor &&
                      ratioNum > 1
                    const modelVendor = vendorOfModel(m)

                    return (
                      <div
                        key={m}
                        className={`flex flex-col gap-2 p-2.5 transition-colors ${
                          isSelected ? 'bg-primary/[0.03]' : ''
                        }`}
                      >
                        <div className='flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between'>
                          <div className='flex min-w-0 flex-1 flex-wrap items-center gap-2'>
                            <Checkbox
                              checked={isSelected}
                              onCheckedChange={(v) => toggle(m, Boolean(v))}
                              className='shrink-0'
                            />
                            <span className='font-mono text-xs font-semibold sm:text-sm'>
                              {m}
                            </span>
                            {modelVendor !== NO_VENDOR && (
                              <Badge
                                variant='secondary'
                                className='shrink-0 text-[10px]'
                              >
                                {modelVendor}
                              </Badge>
                            )}
                            <span className='text-muted-foreground shrink-0 text-[11px] whitespace-nowrap tabular-nums'>
                              {t('Wholesale: {{ratio}}', {
                                ratio: floor.toFixed(2),
                              })}
                            </span>
                          </div>

                          <div className='flex shrink-0 items-center gap-2 pl-6 sm:pl-0'>
                            <span className='text-muted-foreground text-xs whitespace-nowrap'>
                              {t('Retail')}
                            </span>
                            <Input
                              value={rawRatio}
                              onChange={(e) =>
                                setRatioInputs((prev) => ({
                                  ...prev,
                                  [m]: e.target.value,
                                }))
                              }
                              placeholder='1.00'
                              disabled={!active}
                              className={`h-7 w-20 text-right text-xs tabular-nums ${
                                ratioInvalid || belowFloor
                                  ? 'border-destructive'
                                  : isMarkup
                                    ? 'border-amber-500 bg-amber-500/10 font-semibold text-amber-700 dark:text-amber-300'
                                    : ''
                              }`}
                            />
                            {isMarkup && (
                              <Badge className='bg-amber-500 text-[10px] text-white tabular-nums hover:bg-amber-500'>
                                {t('Markup +{{pct}}%', {
                                  pct: Math.round((ratioNum - 1) * 100),
                                })}
                              </Badge>
                            )}
                            <Button
                              type='button'
                              size='xs'
                              variant={
                                expandedLimitModel === m ? 'default' : 'outline'
                              }
                              disabled={!active}
                              onClick={() =>
                                setExpandedLimitModel((cur) =>
                                  cur === m ? null : m
                                )
                              }
                            >
                              {t('Limits')}
                            </Button>
                            {belowFloor && (
                              <Badge
                                variant='destructive'
                                className='text-[10px]'
                              >
                                {t('Below wholesale')}
                              </Badge>
                            )}
                          </div>
                        </div>

                        {active &&
                          (limitInputs[m] || expandedLimitModel === m) && (
                            <div className='flex flex-col gap-1.5 pl-6'>
                              {(() => {
                                const badges = formatLimitBadges(
                                  limitInputs[m] ?? emptyLimitDraft(),
                                  t
                                )
                                if (
                                  badges.length === 0 &&
                                  expandedLimitModel !== m
                                ) {
                                  return null
                                }
                                return badges.length > 0 ? (
                                  <div className='flex flex-wrap gap-1'>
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
                                ) : null
                              })()}
                              {expandedLimitModel === m && (
                                <>
                                  {modelsQuery.data?.parent_model_limits?.[
                                    m
                                  ] && (
                                    <p className='text-muted-foreground text-xs'>
                                      {t('Shared parent limits')} ·{' '}
                                      {formatLimitBadges(
                                        limitToDraft(
                                          modelsQuery.data.parent_model_limits[
                                            m
                                          ]
                                        ),
                                        t
                                      ).join(' · ')}
                                    </p>
                                  )}
                                  {modelsQuery.data?.reseller_model_limits?.[
                                    m
                                  ] && (
                                    <p className='text-muted-foreground text-xs'>
                                      {t('Distributor')} ·{' '}
                                      {formatLimitBadges(
                                        limitToDraft(
                                          modelsQuery.data
                                            .reseller_model_limits[m]
                                        ),
                                        t
                                      ).join(' · ')}
                                    </p>
                                  )}
                                  <CustomOrgModelLimitFields
                                    value={limitInputs[m] ?? emptyLimitDraft()}
                                    onChange={(next) =>
                                      setLimitInputs((prev) => ({
                                        ...prev,
                                        [m]: next,
                                      }))
                                    }
                                  />
                                </>
                              )}
                            </div>
                          )}
                      </div>
                    )
                  })}
                </div>
              )}
            </div>
          </div>
        )}

        <DialogFooter>
          <Button variant='outline' onClick={props.onClose}>
            {t('Cancel')}
          </Button>
          <Button
            onClick={() => mutation.mutate()}
            disabled={loading || invalid || mutation.isPending}
          >
            {mutation.isPending && (
              <Loader2 className='mr-2 h-4 w-4 animate-spin' />
            )}
            {t('Save')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
