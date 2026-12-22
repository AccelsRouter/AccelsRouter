import { useEffect, useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { toIntlLocale } from '@/i18n/languages'
import { Search, Sparkles } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { matchesSource } from '@/lib/distributor-sources'
import { formatNumber } from '@/lib/format'
import { ratioForModel, sourceRateKey } from '@/lib/wholesale-ratio'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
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
import { SourceFilter, SourceTags } from '@/components/distributor-sources'
import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import {
  ModelPricingSheetActions,
  type ModelPricingSheetRow,
  type SheetImportMode,
  type ValidatedSheetRow,
} from '@/components/model-pricing-sheet-dialog'
import { getResellerModelUpstreams } from './api'
import {
  initialChannels,
  cheapestChannels,
  supplierCost,
  defaultChannels,
  selectedRouting,
  offerSources,
} from './reseller-model-routing'
import type {
  Organization,
  ResellerModelCatalogItem,
  ResellerRoutingRule,
  ResellerUpstreamOffer,
} from './types'

export type ResellerModelPickerDraft = {
  allowedModels: string[]
  wholesaleRatios: Record<string, number>
  modelLimits: Record<string, OrgModelLimit>
  channelIds: number[]
  rules: ResellerRoutingRule[]
  fallback: boolean
  affinityOff: boolean
  valid: boolean
  uncoveredModels: string[]
}

type Props = {
  org: Organization
  onDraftChange: (draft: ResellerModelPickerDraft | null) => void
}

type BillingFilter = 'ALL' | 'TOKEN' | 'PER_CALL' | 'TASK_PLUGIN'
type SelectionFilter = 'ALL' | 'SELECTED' | 'UNSELECTED'

function isUpstreamUsable(u: ResellerUpstreamOffer): boolean {
  return u.channel_status === 1 && !u.model_missing
}

function formatRatio(n: number): string {
  return Number(n.toFixed(4)).toString()
}

function upstreamNatureSummary(o: ResellerUpstreamOffer): string[] {
  const tags: string[] = []

  if (o.variant) tags.push(o.variant)
  if (o.concurrency != null && o.concurrency > 0)
    tags.push(`C:${o.concurrency}`)
  if (o.prompt_retention) tags.push(o.prompt_retention)
  if (o.data_region) tags.push(o.data_region)
  return tags
}

const emptyModels: ResellerModelCatalogItem[] = []

export function ResellerModelPicker(props: Props) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const org = props.org

  const catalogQuery = useQuery({
    queryKey: ['admin-reseller-model-upstreams', org.id],
    queryFn: () => getResellerModelUpstreams(org.id),
    refetchOnMount: 'always',
  })

  const [initializedOrgId, setInitializedOrgId] = useState<number | null>(null)
  const [selectedModels, setSelectedModels] = useState<Record<string, boolean>>(
    {}
  )
  const [modelChannels, setModelChannels] = useState<Record<string, number[]>>(
    {}
  )
  const [wholesaleInputs, setWholesaleInputs] = useState<
    Record<string, string>
  >({})
  const [limitInputs, setLimitInputs] = useState<
    Record<string, OrgModelLimitDraft>
  >({})
  const [expandedLimitModel, setExpandedLimitModel] = useState<string | null>(
    null
  )
  const [batchLimitOpen, setBatchLimitOpen] = useState(false)
  const [batchLimitDraft, setBatchLimitDraft] =
    useState<OrgModelLimitDraft>(emptyLimitDraft())
  const [fallback, setFallback] = useState(false)
  const [affinityOff, setAffinityOff] = useState(false)

  const [search, setSearch] = useState('')
  const [vendorFilter, setVendorFilter] = useState('ALL')
  const [source, setSource] = useState('all')
  const [billingFilter, setBillingFilter] = useState<BillingFilter>('ALL')
  const [selectionFilter, setSelectionFilter] = useState<SelectionFilter>('ALL')
  const [batchRatio, setBatchRatio] = useState('0.85')
  const [batchMarkupPct, setBatchMarkupPct] = useState('5')

  const data = catalogQuery.isFetchedAfterMount ? catalogQuery.data : undefined
  if (data && initializedOrgId !== data.reseller_org_id) {
    const nextSelected: Record<string, boolean> = {}
    const nextChannels: Record<string, number[]> = {}
    const nextRatios: Record<string, string> = {}
    const nextLimits: Record<string, OrgModelLimitDraft> = {}
    for (const [key, value] of Object.entries(org.wholesale_ratios ?? {})) {
      if (key.startsWith('=~source/'))
        nextRatios[key.slice(1)] = formatRatio(value)
    }

    for (const m of data.models) {
      if (m.allowed) {
        nextSelected[m.model_name] = true
      }
      if (m.wholesale_ratio != null) {
        nextRatios[m.model_name] = formatRatio(m.wholesale_ratio)
      }
      if (m.model_limit) {
        nextLimits[m.model_name] = limitToDraft(m.model_limit)
      }
      const chosen = initialChannels(m.upstreams)
      if (chosen.length > 0) {
        nextChannels[m.model_name] = chosen
      }
    }

    setSelectedModels(nextSelected)
    setModelChannels(nextChannels)
    setWholesaleInputs(nextRatios)
    setLimitInputs(nextLimits)
    setFallback(data.fallback)
    setAffinityOff(data.affinity_off)
    setInitializedOrgId(data.reseller_org_id)
  }

  const models = useMemo(() => {
    if (!data) return emptyModels
    return data.models.filter(
      (m) =>
        selectedModels[m.model_name] ||
        m.upstreams.some((u) => !u.model_missing)
    )
  }, [data, selectedModels])

  const vendorCounts = useMemo(() => {
    const counts = new Map<string, number>()
    for (const m of models) {
      const v = m.vendor || t('Other')
      counts.set(v, (counts.get(v) ?? 0) + 1)
    }
    return Array.from(counts.entries()).sort((a, b) => a[0].localeCompare(b[0]))
  }, [models, t])

  const filteredModels = useMemo(() => {
    const q = search.trim().toLowerCase()
    return models.filter((m) => {
      const vendorName = m.vendor || t('Other')
      if (vendorFilter !== 'ALL' && vendorName !== vendorFilter) return false
      if (q && !m.model_name.toLowerCase().includes(q)) return false
      if (
        !matchesSource(
          source,
          offerSources(m.upstreams, modelChannels[m.model_name])
        )
      )
        return false
      if (billingFilter === 'TOKEN' && m.quota_type !== 0) return false
      if (billingFilter === 'PER_CALL' && m.quota_type !== 1) return false
      if (billingFilter === 'TASK_PLUGIN' && !m.is_task_plugin) return false
      const isSelected = Boolean(selectedModels[m.model_name])
      if (selectionFilter === 'SELECTED' && !isSelected) return false
      if (selectionFilter === 'UNSELECTED' && isSelected) return false
      return true
    })
  }, [
    models,
    search,
    vendorFilter,
    source,
    modelChannels,
    billingFilter,
    selectionFilter,
    selectedModels,
    t,
  ])

  const draft = useMemo<ResellerModelPickerDraft>(() => {
    const allowedModels: string[] = []
    const wholesaleRatios: Record<string, number> = {}
    const modelLimits: Record<string, OrgModelLimit> = {}
    let valid = true

    for (const m of models) {
      const isSelected = Boolean(selectedModels[m.model_name])
      if (isSelected) {
        allowedModels.push(m.model_name)
        const rawRatio = (wholesaleInputs[m.model_name] ?? '').trim()
        if (rawRatio !== '') {
          const parsed = Number(rawRatio)
          if (!Number.isFinite(parsed) || parsed <= 0 || parsed > 2) {
            valid = false
          } else {
            wholesaleRatios[m.model_name] = Math.round(parsed * 100) / 100
          }
        }
        for (const kind of offerSources(
          m.upstreams,
          modelChannels[m.model_name]
        )) {
          if (!kind) continue
          const key = sourceRateKey(m.model_name, kind)
          const input = wholesaleInputs[key]
          if (input == null) continue
          if (input.trim() === '') {
            wholesaleRatios[key] = 0
            continue
          }
          const parsed = Number(input)
          if (!Number.isFinite(parsed) || parsed <= 0 || parsed > 2) {
            valid = false
          } else {
            wholesaleRatios[key] = Math.round(parsed * 100) / 100
          }
        }
        const limDraft = limitInputs[m.model_name]
        if (limDraft) {
          if (!isDraftValid(limDraft)) {
            valid = false
          } else {
            const parsedLim = draftToLimit(limDraft)
            if (parsedLim) {
              modelLimits[m.model_name] = parsedLim
            }
          }
        }
      }
    }

    return {
      allowedModels,
      wholesaleRatios,
      modelLimits,
      ...selectedRouting(models, selectedModels, modelChannels),
      fallback,
      affinityOff,
      valid,
    }
  }, [
    models,
    selectedModels,
    wholesaleInputs,
    limitInputs,
    modelChannels,
    fallback,
    affinityOff,
  ])

  const ready = initializedOrgId === org.id && !catalogQuery.isError
  const { onDraftChange } = props
  useEffect(() => {
    onDraftChange(ready ? draft : null)
  }, [draft, ready, onDraftChange])

  const toggleModel = (item: ResellerModelCatalogItem, checked: boolean) => {
    setSelectedModels((prev) => ({ ...prev, [item.model_name]: checked }))
    if (checked) {
      setModelChannels((prev) => {
        if ((prev[item.model_name] ?? []).length > 0) return prev
        return {
          ...prev,
          [item.model_name]: defaultChannels(item.upstreams, source),
        }
      })
    }
  }

  const toggleUpstream = (modelName: string, channelId: number) => {
    setSelectedModels((prev) => ({ ...prev, [modelName]: true }))
    setModelChannels((prev) => {
      const current = prev[modelName] ?? []
      const exists = current.includes(channelId)
      const next = exists
        ? current.filter((id) => id !== channelId)
        : [...current, channelId]
      return { ...prev, [modelName]: next }
    })
  }

  const selectAllFiltered = () => {
    setSelectedModels((prev) => {
      const next = { ...prev }
      for (const m of filteredModels) {
        if (m.upstreams.some(isUpstreamUsable)) next[m.model_name] = true
      }
      return next
    })
    setModelChannels((prev) => {
      const next = { ...prev }
      for (const m of filteredModels) {
        if ((next[m.model_name] ?? []).length === 0) {
          next[m.model_name] = defaultChannels(m.upstreams, source)
        }
      }
      return next
    })
  }

  const clearFiltered = () => {
    setSelectedModels((prev) => {
      const next = { ...prev }
      for (const m of filteredModels) {
        delete next[m.model_name]
      }
      return next
    })
  }

  const autoPickCheapestForSelected = () => {
    setModelChannels((prev) =>
      cheapestChannels(filteredModels, selectedModels, prev, source)
    )
  }

  const applyBatchFixedRatio = () => {
    const parsed = Number(batchRatio)
    if (!Number.isFinite(parsed) || parsed <= 0 || parsed > 2) return
    const rounded = Math.round(parsed * 100) / 100
    setWholesaleInputs((prev) => {
      const next = { ...prev }
      for (const m of filteredModels) {
        if (selectedModels[m.model_name]) {
          const key =
            source && source !== 'all' && source !== 'mixed'
              ? sourceRateKey(m.model_name, source)
              : m.model_name
          next[key] = formatRatio(rounded)
        }
      }
      return next
    })
  }

  const applyBatchMarkup = () => {
    const markup = Number(batchMarkupPct)
    if (!Number.isFinite(markup)) return
    setWholesaleInputs((prev) => {
      const next = { ...prev }
      for (const m of filteredModels) {
        if (!selectedModels[m.model_name]) continue
        const chosen = modelChannels[m.model_name] ?? []
        const basePct = supplierCost(
          m.upstreams,
          chosen,
          source && source !== 'all' && source !== 'mixed' ? source : undefined
        ).base
        const raw = Math.min(2, Math.max(0.01, (basePct + markup) / 100))
        const ratio = Math.round(raw * 100) / 100
        const key =
          source && source !== 'all' && source !== 'mixed'
            ? sourceRateKey(m.model_name, source)
            : m.model_name
        next[key] = formatRatio(ratio)
      }
      return next
    })
  }

  const applyBatchLimits = () => {
    if (!isDraftValid(batchLimitDraft)) return
    setLimitInputs((prev) => {
      const next = { ...prev }
      for (const m of filteredModels) {
        if (selectedModels[m.model_name]) {
          next[m.model_name] = { ...batchLimitDraft }
        }
      }
      return next
    })
    setBatchLimitOpen(false)
  }

  if (catalogQuery.isError) {
    return (
      <ErrorState
        title={t('Failed to load models')}
        onRetry={() => void catalogQuery.refetch()}
      />
    )
  }
  if (!ready) {
    return (
      <LoadingState message={t('Loading models & supplier upstreams...')} />
    )
  }

  if (models.length === 0) {
    return (
      <EmptyState
        title={t('No enabled upstream models')}
        description={t(
          'Enable at least one platform channel with models before configuring resellers.'
        )}
      />
    )
  }

  return (
    <div className='flex min-h-0 flex-1 flex-col gap-3'>
      {draft.uncoveredModels.length > 0 && (
        <Alert>
          <AlertDescription className='flex flex-wrap items-center gap-2'>
            <Button
              type='button'
              size='xs'
              variant='outline'
              onClick={() => {
                setSelectedModels((prev) => {
                  const next = { ...prev }
                  for (const model of draft.uncoveredModels) delete next[model]
                  return next
                })
              }}
            >
              {t('Deselect models without a usable upstream')}
            </Button>
            <span className='max-h-14 min-w-0 flex-1 overflow-y-auto text-xs break-all'>
              {draft.uncoveredModels.join(', ')}
            </span>
          </AlertDescription>
        </Alert>
      )}
      <div className='bg-muted/30 flex flex-col gap-2 rounded-md border p-2.5'>
        <div className='flex flex-col gap-2 lg:flex-row lg:items-center'>
          <div className='relative flex-1'>
            <Search className='text-muted-foreground absolute top-2.5 left-2.5 h-4 w-4' />
            <Input
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder={t('Search model name...')}
              className='h-8 pl-8 text-xs'
            />
          </div>
          <div className='flex flex-wrap items-center gap-1.5'>
            <SourceFilter value={source} change={setSource} />
            <select
              value={billingFilter}
              onChange={(e) =>
                setBillingFilter(e.target.value as BillingFilter)
              }
              className='bg-background h-8 rounded-md border px-2 text-xs'
              aria-label={t('Billing')}
            >
              <option value='ALL'>{t('Billing')}</option>
              <option value='TOKEN'>{t('Token billing')}</option>
              <option value='PER_CALL'>{t('Per-call billing')}</option>
              <option value='TASK_PLUGIN'>{t('Task plugin')}</option>
            </select>
            <select
              value={selectionFilter}
              onChange={(e) =>
                setSelectionFilter(e.target.value as SelectionFilter)
              }
              className='bg-background h-8 rounded-md border px-2 text-xs'
              aria-label={t('Selection status')}
            >
              <option value='ALL'>
                {t('All')} ({models.length})
              </option>
              <option value='SELECTED'>
                {t('Selected')} ({draft.allowedModels.length})
              </option>
              <option value='UNSELECTED'>{t('Unselected')}</option>
            </select>
            <Button
              type='button'
              size='xs'
              variant='outline'
              onClick={selectAllFiltered}
            >
              {t('Select filtered')}
            </Button>
            <Button
              type='button'
              size='xs'
              variant='outline'
              onClick={clearFiltered}
            >
              {t('Clear filtered')}
            </Button>
            <ModelPricingSheetActions
              scope='admin'
              catalog={models
                .filter((m) => m.upstreams.some(isUpstreamUsable))
                .map((m) => m.model_name)}
              currentRows={models
                .filter((m) => selectedModels[m.model_name])
                .map((m): ModelPricingSheetRow => {
                  const lim = limitInputs[m.model_name]
                  return {
                    model_name: m.model_name,
                    ratio: wholesaleInputs[m.model_name] ?? '',
                    daily_spend_usd: lim?.dailyUsd ?? '',
                    monthly_spend_usd: lim?.monthlyUsd ?? '',
                    max_concurrency: lim?.concurrency ?? '',
                    rpm: lim?.rpm ?? '',
                    tpm: lim?.tpm ?? '',
                  }
                })}
              onApply={(rows: ValidatedSheetRow[], mode: SheetImportMode) => {
                const byName = new Map(models.map((m) => [m.model_name, m]))
                setSelectedModels((prev) => {
                  const next = mode === 'replace' ? {} : { ...prev }
                  for (const r of rows) next[r.modelName] = true
                  return next
                })
                setModelChannels((prev) => {
                  const next = { ...prev }
                  for (const r of rows) {
                    if (!next[r.modelName] || next[r.modelName].length === 0) {
                      const item = byName.get(r.modelName)
                      if (item) {
                        const def = defaultChannels(item.upstreams, 'all')
                        if (def.length > 0) next[r.modelName] = def
                      }
                    }
                  }
                  return next
                })
                setWholesaleInputs((prev) => {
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
          </div>
        </div>

        <div className='flex flex-wrap gap-1'>
          <Button
            type='button'
            size='xs'
            variant={vendorFilter === 'ALL' ? 'default' : 'outline'}
            onClick={() => setVendorFilter('ALL')}
          >
            {t('All vendors')} ({models.length})
          </Button>
          {vendorCounts.map(([vendor, count]) => (
            <Button
              key={vendor}
              type='button'
              size='xs'
              variant={vendorFilter === vendor ? 'default' : 'outline'}
              onClick={() => setVendorFilter(vendor)}
            >
              {vendor} ({count})
            </Button>
          ))}
        </div>

        <div className='flex flex-wrap items-center gap-2 border-t pt-2 text-xs'>
          <Button
            type='button'
            size='xs'
            variant='secondary'
            className='gap-1'
            disabled={source === 'mixed'}
            onClick={autoPickCheapestForSelected}
          >
            <Sparkles className='h-3 w-3' />
            {t('Auto-pick cheapest upstream')}
          </Button>
          <div className='flex items-center gap-1'>
            <span className='text-muted-foreground'>
              {t('Highest among sources')} · {t('Markup +')}
            </span>
            <Input
              value={batchMarkupPct}
              onChange={(e) => setBatchMarkupPct(e.target.value)}
              className='h-7 w-14 text-center text-xs tabular-nums'
            />
            <span className='text-muted-foreground'>%</span>
            <Button
              type='button'
              size='xs'
              variant='outline'
              onClick={applyBatchMarkup}
            >
              {t('Apply')}
            </Button>
          </div>
          <div className='flex items-center gap-1'>
            <span className='text-muted-foreground'>{t('Set ratio')}</span>
            <Input
              value={batchRatio}
              onChange={(e) => setBatchRatio(e.target.value)}
              className='h-7 w-16 text-center text-xs tabular-nums'
            />
            <Button
              type='button'
              size='xs'
              variant='outline'
              onClick={applyBatchFixedRatio}
            >
              {t('Apply')}
            </Button>
          </div>
          <Button
            type='button'
            size='xs'
            variant={batchLimitOpen ? 'default' : 'outline'}
            onClick={() => setBatchLimitOpen((v) => !v)}
          >
            {t('Batch limits')}
          </Button>
          <div className='ml-auto flex items-center gap-3'>
            <Label className='flex cursor-pointer items-center gap-1.5 text-xs'>
              <Switch checked={fallback} onCheckedChange={setFallback} />
              {t('Fallback to platform')}
            </Label>
            <Label className='flex cursor-pointer items-center gap-1.5 text-xs'>
              <Switch
                checked={!affinityOff}
                onCheckedChange={(v) => setAffinityOff(!v)}
              />
              {t('Sticky affinity')}
            </Label>
          </div>
        </div>
        {batchLimitOpen && (
          <div className='flex flex-col gap-2 border-t pt-2'>
            <CustomOrgModelLimitFields
              value={batchLimitDraft}
              onChange={setBatchLimitDraft}
            />
            <div className='flex justify-end gap-2'>
              <Button
                type='button'
                size='xs'
                variant='outline'
                onClick={() => setBatchLimitOpen(false)}
              >
                {t('Cancel')}
              </Button>
              <Button type='button' size='xs' onClick={applyBatchLimits}>
                {t('Apply to selected')}
              </Button>
            </div>
          </div>
        )}
      </div>

      <div className='min-h-0 flex-1 overflow-y-auto rounded-md border'>
        {filteredModels.length === 0 ? (
          <div className='text-muted-foreground p-6 text-center text-sm'>
            {t('No matching models')}
          </div>
        ) : (
          <div className='divide-y'>
            {filteredModels.map((item) => {
              const isSelected = Boolean(selectedModels[item.model_name])
              const offers = item.upstreams.filter((u) => !u.model_missing)
              const chosen = modelChannels[item.model_name] ?? []
              const rawRatio = wholesaleInputs[item.model_name] ?? ''
              const ratioNum = Number(rawRatio)
              const ratioInvalid =
                isSelected &&
                rawRatio.trim() !== '' &&
                (!Number.isFinite(ratioNum) || ratioNum <= 0 || ratioNum > 2)
              const isMarkup =
                isSelected &&
                rawRatio.trim() !== '' &&
                !ratioInvalid &&
                ratioNum > 1

              const cost = supplierCost(item.upstreams, chosen)
              const kinds = offerSources(item.upstreams, chosen).filter(Boolean)
              const fallbackRate =
                rawRatio.trim() && !ratioInvalid
                  ? ratioNum
                  : ratioForModel(item.model_name, org.wholesale_ratios ?? {})
              const belowCost =
                isSelected &&
                (kinds.length
                  ? kinds.some((kind) => {
                      const input =
                        wholesaleInputs[sourceRateKey(item.model_name, kind)]
                      const configured = Number(input)
                      const price =
                        input?.trim() && configured > 0 && configured <= 2
                          ? configured
                          : fallbackRate
                      return (
                        price * 100 + 1e-8 <
                        supplierCost(item.upstreams, chosen, kind).highest
                      )
                    })
                  : fallbackRate * 100 + 1e-8 < cost.highest)

              return (
                <div
                  key={item.model_name}
                  className={`flex flex-col gap-2 p-2.5 transition-colors ${
                    isSelected ? 'bg-primary/[0.03]' : ''
                  }`}
                >
                  <div className='flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between'>
                    <div className='flex min-w-0 items-center gap-2'>
                      <Checkbox
                        checked={isSelected}
                        onCheckedChange={(v) => toggleModel(item, Boolean(v))}
                      />
                      <span className='font-mono text-xs font-semibold break-all sm:text-sm'>
                        {item.model_name}
                      </span>
                      <SourceTags
                        sources={offerSources(item.upstreams, chosen)}
                      />
                      {item.vendor && (
                        <Badge variant='secondary' className='text-[10px]'>
                          {item.vendor}
                        </Badge>
                      )}
                      <Badge variant='outline' className='text-[10px]'>
                        {item.quota_type === 1
                          ? t('Per-call billing')
                          : t('Token billing')}
                      </Badge>
                      {item.is_task_plugin && (
                        <Badge variant='outline' className='text-[10px]'>
                          {t('Task plugin')}
                        </Badge>
                      )}
                      {item.min_discount_pct != null && (
                        <span className='text-[11px] font-medium text-emerald-600 dark:text-emerald-400'>
                          {t('Best upstream: {{pct}}%', {
                            pct: item.min_discount_pct,
                          })}
                        </span>
                      )}
                    </div>

                    <div className='flex shrink-0 items-center gap-2 pl-6 sm:pl-0'>
                      <span className='text-muted-foreground text-xs'>
                        {t('Wholesale')}
                      </span>
                      <Input
                        value={rawRatio}
                        onChange={(e) =>
                          setWholesaleInputs((prev) => ({
                            ...prev,
                            [item.model_name]: e.target.value,
                          }))
                        }
                        placeholder='1.00'
                        disabled={!isSelected}
                        className={`h-7 w-20 text-right text-xs tabular-nums ${
                          ratioInvalid || belowCost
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
                          expandedLimitModel === item.model_name
                            ? 'default'
                            : 'outline'
                        }
                        disabled={!isSelected}
                        onClick={() =>
                          setExpandedLimitModel((cur) =>
                            cur === item.model_name ? null : item.model_name
                          )
                        }
                      >
                        {t('Limits')}
                      </Button>
                      {isSelected && cost.missing && (
                        <Badge variant='outline'>
                          {t('Missing supplier discount')}
                        </Badge>
                      )}
                      {belowCost && (
                        <Badge variant='destructive' className='text-[10px]'>
                          {t('Below cost')}
                        </Badge>
                      )}
                    </div>
                  </div>
                  {isSelected && kinds.length > 0 && (
                    <div className='flex flex-wrap gap-2 pl-6 text-xs'>
                      {kinds.map((kind) => {
                        const key = sourceRateKey(item.model_name, kind)
                        const raw = wholesaleInputs[key] ?? ''
                        const ratio = Number(raw)
                        const invalid =
                          raw.trim() !== '' &&
                          (!Number.isFinite(ratio) || ratio <= 0 || ratio > 2)
                        const supplier = supplierCost(
                          item.upstreams,
                          chosen,
                          kind
                        )
                        return (
                          <Label
                            key={key}
                            className='flex items-center gap-1.5'
                          >
                            <SourceTags sources={[kind]} />
                            <Input
                              aria-label={item.model_name + ' · ' + kind + ' %'}
                              aria-invalid={invalid}
                              value={raw}
                              onChange={(event) =>
                                setWholesaleInputs((prev) => ({
                                  ...prev,
                                  [key]: event.target.value,
                                }))
                              }
                              placeholder={formatRatio(fallbackRate)}
                              className={`h-7 w-20 text-right text-xs tabular-nums ${invalid ? 'border-destructive' : ''}`}
                            />
                            {supplier.highest > 0 && (
                              <span className='text-muted-foreground'>
                                {t('Cost')}{' '}
                                {formatNumber(supplier.highest, locale)}%
                              </span>
                            )}
                          </Label>
                        )
                      })}
                    </div>
                  )}
                  {isSelected &&
                    (limitInputs[item.model_name] ||
                      expandedLimitModel === item.model_name) && (
                      <div className='flex flex-col gap-1.5 pl-6'>
                        {(() => {
                          const badges = formatLimitBadges(
                            limitInputs[item.model_name] ?? emptyLimitDraft(),
                            t
                          )
                          if (
                            badges.length === 0 &&
                            expandedLimitModel !== item.model_name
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
                        {expandedLimitModel === item.model_name && (
                          <CustomOrgModelLimitFields
                            value={
                              limitInputs[item.model_name] ?? emptyLimitDraft()
                            }
                            onChange={(next) =>
                              setLimitInputs((prev) => ({
                                ...prev,
                                [item.model_name]: next,
                              }))
                            }
                          />
                        )}
                      </div>
                    )}

                  <div className='flex flex-wrap gap-1.5 pl-6'>
                    {offers.length === 0 ? (
                      <span className='text-destructive text-xs'>
                        {t('No enabled upstream channel serves this model')}
                      </span>
                    ) : (
                      offers
                        .sort((a, b) => {
                          const oa = chosen.indexOf(a.channel_id)
                          const ob = chosen.indexOf(b.channel_id)
                          if (oa >= 0 && ob >= 0) return oa - ob
                          if (oa >= 0) return -1
                          if (ob >= 0) return 1
                          return 0
                        })
                        .map((u) => {
                          const order = chosen.indexOf(u.channel_id)
                          const checked = order >= 0
                          const isDisabled = u.channel_status !== 1
                          const isUnavailable = !isUpstreamUsable(u)
                          const natures = upstreamNatureSummary(u)
                          const terms = u.terms ?? [
                            {
                              source: u.source ?? '',
                              discount_pct: u.discount_pct,
                            },
                          ]
                          return (
                            <button
                              key={u.channel_id}
                              type='button'
                              onClick={() =>
                                toggleUpstream(item.model_name, u.channel_id)
                              }
                              className={`flex items-center gap-1.5 rounded-md border px-2 py-1 text-left text-[11px] transition-colors ${
                                checked
                                  ? isUnavailable
                                    ? 'text-foreground border-dashed border-amber-500/60 bg-amber-500/10 font-medium'
                                    : 'border-primary bg-primary/10 text-foreground font-medium'
                                  : 'border-border bg-background text-muted-foreground hover:border-foreground/30'
                              } ${isUnavailable && !checked ? 'opacity-60' : ''}`}
                            >
                              <span
                                className={`inline-block h-2 w-2 rounded-full ${
                                  checked
                                    ? isUnavailable
                                      ? 'bg-amber-500'
                                      : 'bg-primary'
                                    : 'bg-muted-foreground/30'
                                }`}
                              />
                              {checked && chosen.length > 1 && (
                                <span className='bg-primary text-primary-foreground rounded px-1 text-[10px] font-semibold tabular-nums'>
                                  #{order + 1}
                                </span>
                              )}
                              <span>{u.channel_name}</span>
                              {isDisabled && (
                                <span className='rounded bg-amber-500/15 px-1 text-[10px] text-amber-700 dark:text-amber-400'>
                                  {t('Disabled')}
                                </span>
                              )}
                              {u.supplier_name && (
                                <span className='opacity-75'>
                                  ({u.supplier_name})
                                </span>
                              )}
                              {terms.map((term, index) => (
                                <span
                                  className='bg-muted inline-flex items-center gap-1 rounded px-1'
                                  key={index}
                                >
                                  <SourceTags sources={[term.source]} />
                                  {term.discount_pct == null
                                    ? t('Missing supplier discount')
                                    : formatNumber(term.discount_pct, locale) +
                                      '%'}
                                </span>
                              ))}
                              {natures.length > 0 && (
                                <span className='opacity-70'>
                                  · {natures.join(' / ')}
                                </span>
                              )}
                            </button>
                          )
                        })
                    )}
                  </div>
                </div>
              )
            })}
          </div>
        )}
      </div>
    </div>
  )
}
