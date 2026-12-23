/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
/*
Admin "Organizations" page — table of enterprise/reseller organizations
with create, edit, invoiced credit (top-up), and a per-org ledger dialog.

Backend: /api/admin/organizations (see controller/organization_admin.go).
*/
import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Loader2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { handleServerError } from '@/lib/handle-server-error'
import { modelMatchesToken } from '@/lib/model-match'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { Switch } from '@/components/ui/switch'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import { ModelMultiPicker } from '@/components/model-multi-picker'
import { ModelRatioRows } from '@/components/model-ratio-rows'
import { getChannelTypeConfig } from '@/features/channels/lib/channel-type-config'
import { getChannelModelSummaries } from '@/features/system-settings/api'
import { previewDistribution, updateOrganization } from './api'
import { ImpactDialog } from './distribution-impact'
import { InheritancePreview } from './inheritance-preview'
import { Field } from './organization-fields'
import { parseModelsField } from './organization-format'
import { OrganizationSettings } from './organization-settings'
import {
  ResellerModelPicker,
  type ResellerModelPickerDraft,
} from './reseller-model-picker'
import { needsBoundChannel, applyModelRates } from './reseller-model-routing'
import { RoutingPanel } from './routing-panel'
import type {
  Organization,
  OrgStatus,
  RoutingDraft,
  UpdateOrgPayload,
} from './types'

// Tabs of the reseller edit dialog; enterprise orgs keep the single form.
export type EditTab = 'basics' | 'reseller' | 'scope' | 'permissions'

type EditOrgProps = {
  org: Organization | null
  onClose: () => void
  onSaved: () => void
}
export function EditOrgDialog(props: EditOrgProps) {
  if (!props.org) return null
  return <OrganizationForm key={props.org.id} {...props} org={props.org} />
}

function OrganizationForm(props: EditOrgProps & { org: Organization }) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const org = props.org
  const [resellerMode, setResellerMode] = useState<'model' | 'channel'>('model')
  const [pickerDraft, setPickerDraft] =
    useState<ResellerModelPickerDraft | null>(null)
  const [name, setName] = useState(org.name)
  const [priceGroup, setPriceGroup] = useState(org.price_group)
  const [status, setStatus] = useState<OrgStatus>(org.status)
  const [remark, setRemark] = useState(org.remark)
  const [wholesaleRatios, setWholesaleRatios] = useState<
    Record<string, number>
  >(org.wholesale_ratios ?? {})
  const [wholesaleValid, setWholesaleValid] = useState(true)
  const [allowedModels, setAllowedModels] = useState(() =>
    parseModelsField(org.allowed_models).join('\n')
  )
  const [manage, setManage] = useState(!!org.manage_children)
  const [scope, setScope] = useState(
    () =>
      org.model_scope ||
      (parseModelsField(org.allowed_models).length ? 'custom' : 'inherit')
  )
  const [resetRoute, setResetRoute] = useState(false)
  const [directPay, setDirectPay] = useState(org.direct_pay_enabled ?? false)
  const isReseller = org.type === 'reseller'
  // Reseller edit is tabbed (basics / pricing & offerable models / upstream
  // routing). Panels stay mounted so unsaved matrix edits survive tab switches.
  const [tab, setTab] = useState<EditTab>('basics')
  // Union of the bound channels' models (and the bound-channel count),
  // reported live by the routing panel so the offerable-model picker can
  // flag entries no bound channel serves — and the save can refuse them.
  const [covered, setCovered] = useState<string[]>([])
  const [boundCount, setBoundCount] = useState(0)
  const [boundProviders, setBoundProviders] = useState<Map<string, string[]>>(
    () => new Map()
  )
  const [channelDraft, setChannelDraft] = useState<RoutingDraft | null>(null)

  const offerableList = allowedModels
    .split(/[\n,]/)
    .map((m) => m.trim())
    .filter(Boolean)
  // Offerable models no bound channel serves. Only meaningful once at least
  // one channel is bound; before that the routing tab itself says so.
  const uncovered = (() => {
    if (!isReseller || offerableList.length === 0) return [] as string[]
    if (boundCount === 0) return offerableList
    return offerableList.filter(
      (e) => !covered.some((m) => modelMatchesToken(e, m))
    )
  })()
  const editingRoute = isReseller && tab === 'reseller'
  const useModelPicker =
    editingRoute && resellerMode === 'model' && !!pickerDraft
  const pickerPending =
    editingRoute && (resellerMode === 'model' ? !pickerDraft : !channelDraft)
  const wouldClearAllowlist =
    useModelPicker &&
    offerableList.length > 0 &&
    pickerDraft.allowedModels.length === 0
  const coverageBlocked = useModelPicker
    ? needsBoundChannel(
        pickerDraft.fallback,
        pickerDraft.uncoveredModels,
        pickerDraft.allowedModels.length,
        pickerDraft.channelIds.length
      )
    : editingRoute &&
      needsBoundChannel(
        !!channelDraft?.fallback,
        uncovered,
        offerableList.length,
        boundCount
      )

  function draftFields(): UpdateOrgPayload {
    if (tab === 'basics') {
      return {
        config_version: org.config_version,
        name: name.trim() !== org.name ? name.trim() : undefined,
        remark:
          remark.trim() !== (org.remark ?? '') ? remark.trim() : undefined,
        status: !isReseller && status !== org.status ? status : undefined,
        price_group:
          !isReseller && priceGroup.trim() !== org.price_group
            ? priceGroup.trim()
            : undefined,
      }
    }
    if (tab === 'permissions') {
      return {
        config_version: org.config_version,
        status: status !== org.status ? status : undefined,
        direct_pay_enabled:
          directPay !== !!org.direct_pay_enabled ? directPay : undefined,
        manage_children:
          !org.parent_reseller_id && manage !== !!org.manage_children
            ? manage
            : undefined,
      }
    }
    if (tab === 'scope')
      return {
        config_version: org.config_version,
        model_scope: scope === 'quoted' ? undefined : scope,
        allowed_models:
          scope === 'quoted'
            ? undefined
            : scope === 'custom'
              ? offerableList
              : [],
      }
    const nextRatios = useModelPicker
      ? applyModelRates(
          wholesaleRatios,
          pickerDraft.allowedModels,
          pickerDraft.wholesaleRatios
        )
      : wholesaleRatios
    const nextModels = useModelPicker
      ? pickerDraft.allowedModels
      : allowedModels
          .split(/[\n,]/)
          .map((m) => m.trim())
          .filter(Boolean)
    const nextScope = nextModels.length ? 'custom' : scope
    const quoted = org.model_scope === 'quoted'
    return {
      config_version: org.config_version,
      wholesale_ratios: nextRatios,
      ...(!quoted ? { allowed_models: nextModels } : {}),
      ...(org.parent_reseller_id && !quoted ? { model_scope: nextScope } : {}),
      ...(useModelPicker ? { model_limits: pickerDraft.modelLimits } : {}),
    }
  }

  const review = useMutation({
    mutationFn: async () => {
      const fields = draftFields()
      if (tab === 'scope' && resetRoute)
        fields.routing = {
          channel_ids: [],
          rules: [],
          fallback: false,
          affinity_off: false,
        }
      if (editingRoute) {
        if (useModelPicker)
          fields.routing = {
            channel_ids: pickerDraft.channelIds,
            rules: pickerDraft.rules,
            fallback: pickerDraft.fallback,
            affinity_off: pickerDraft.affinityOff,
          }
        else if (channelDraft) fields.routing = channelDraft
        else throw new Error('Distributor operation unavailable')
      }
      const id = org.id
      const impact = await previewDistribution(id, {
        ...fields,
        ...fields.routing,
        reset: tab === 'scope' && resetRoute,
      })
      return { id, impact, fields }
    },
    onError: (error) => handleServerError(error),
  })
  const mutation = useMutation({
    mutationFn: (fields: UpdateOrgPayload) =>
      updateOrganization(org.id, fields),
    onSuccess: async (_, fields) => {
      if (fields.routing) {
        await Promise.all(
          ['admin-reseller-model-upstreams', 'reseller-routing'].map((key) =>
            queryClient.invalidateQueries({ queryKey: [key, org.id] })
          )
        )
      }
      toast.success(t('Organization updated'))
      props.onSaved()
      props.onClose()
    },
    onError: (error) => handleServerError(error),
  })

  const settings = {
    org,
    status,
    setStatus,
    directPay,
    setDirectPay,
    manage,
    setManage,
    name,
    setName,
    priceGroup,
    setPriceGroup,
    remark,
    setRemark,
    isReseller,
  }
  const busy = review.isPending || mutation.isPending

  return (
    <Dialog open onOpenChange={(o) => !o && !busy && props.onClose()}>
      <DialogContent
        inert={busy}
        className={
          isReseller
            ? 'flex max-h-[90vh] w-[95vw] flex-col overflow-hidden sm:max-w-5xl'
            : 'sm:max-w-md'
        }
      >
        <DialogHeader>
          <DialogTitle>
            {t('Edit Organization')}
            {org ? ` — ${org.name}` : ''}
          </DialogTitle>
        </DialogHeader>
        {isReseller ? (
          // min-w-0: the dialog is a grid, and without it the widest thing
          // inside (the routing table, which scrolls in its own box) sets the
          // width of everything and the whole dialog scrolls sideways.
          <Tabs
            value={tab}
            onValueChange={(v) => {
              if (!busy) setTab(v as EditTab)
            }}
            className='flex min-h-0 min-w-0 flex-1 flex-col'
          >
            <div className='flex flex-wrap items-center justify-between gap-2'>
              <TabsList className='max-w-full overflow-x-auto'>
                <TabsTrigger value='basics'>{t('Basics')}</TabsTrigger>
                <TabsTrigger value='permissions'>
                  {t('Permissions')}
                </TabsTrigger>
                {!!org.parent_reseller_id && (
                  <TabsTrigger value='scope'>{t('Inheritance')}</TabsTrigger>
                )}
                <TabsTrigger value='reseller' className='gap-1.5'>
                  {t('Upstream, models & pricing')}
                  {editingRoute &&
                    (useModelPicker
                      ? pickerDraft.uncoveredModels.length > 0
                      : uncovered.length > 0) && (
                      <Badge
                        variant='destructive'
                        className='h-4 min-w-4 px-1 text-[10px] tabular-nums'
                      >
                        {useModelPicker
                          ? pickerDraft.uncoveredModels.length
                          : uncovered.length}
                      </Badge>
                    )}
                </TabsTrigger>
              </TabsList>
              {tab === 'reseller' && (
                <div className='bg-muted inline-flex rounded-md p-0.5 text-xs'>
                  <button
                    type='button'
                    onClick={() => setResellerMode('model')}
                    className={`rounded px-2.5 py-1 transition-colors ${
                      resellerMode === 'model'
                        ? 'bg-background text-foreground font-medium shadow-xs'
                        : 'text-muted-foreground hover:text-foreground'
                    }`}
                  >
                    {t('By model (quick)')}
                  </button>
                  <button
                    type='button'
                    onClick={() => {
                      setPickerDraft(null)
                      setResellerMode('channel')
                    }}
                    className={`rounded px-2.5 py-1 transition-colors ${
                      resellerMode === 'channel'
                        ? 'bg-background text-foreground font-medium shadow-xs'
                        : 'text-muted-foreground hover:text-foreground'
                    }`}
                  >
                    {t('By channel (matrix)')}
                  </button>
                </div>
              )}
            </div>
            <TabsContent
              value='permissions'
              className='min-h-0 flex-1 space-y-4 overflow-y-auto pt-3'
            >
              <OrganizationSettings {...settings} permissions />
            </TabsContent>
            <TabsContent
              value='basics'
              keepMounted
              className='min-h-0 flex-1 overflow-y-auto pt-3'
            >
              <div className='flex flex-col gap-3'>
                <OrganizationSettings {...settings} />
              </div>
            </TabsContent>
            {!!org.parent_reseller_id && (
              <TabsContent
                value='scope'
                className='space-y-4 overflow-auto p-2'
              >
                <div className='rounded-xl border p-4'>
                  <p className='font-semibold'>
                    {t('Tier 1 distributor')} #{org.parent_reseller_id}
                  </p>
                  <p className='text-muted-foreground mt-1 text-sm'>
                    {org.bound_channel_names?.join(', ') ||
                      t('Inherited routing')}
                  </p>
                  {!!org.bound_channel_names?.length && (
                    <label className='mt-3 flex items-center justify-between gap-2 text-sm'>
                      {t('Remove local routes and inherit from parent')}
                      <Switch
                        checked={resetRoute}
                        onCheckedChange={setResetRoute}
                      />
                    </label>
                  )}
                </div>
                <label className='grid gap-2 text-sm'>
                  {t('Available models')}
                  <NativeSelect
                    value={scope}
                    onChange={(e) => setScope(e.target.value)}
                  >
                    {scope === 'quoted' && (
                      <NativeSelectOption value='quoted' disabled>
                        {t('Priced individually by primary distributor')}
                      </NativeSelectOption>
                    )}
                    <NativeSelectOption value='inherit'>
                      {t('Inherited')}
                    </NativeSelectOption>
                    <NativeSelectOption value='custom'>
                      {t('Custom')}
                    </NativeSelectOption>
                    <NativeSelectOption value='none'>
                      {t('All models disabled')}
                    </NativeSelectOption>
                  </NativeSelect>
                </label>
                <InheritancePreview
                  id={org.id}
                  scope={scope}
                  reset={resetRoute}
                />
                {scope === 'custom' && (
                  <Textarea
                    aria-label={t('Available models')}
                    rows={7}
                    value={allowedModels}
                    onChange={(e) => setAllowedModels(e.target.value)}
                  />
                )}
                <p className='text-muted-foreground text-sm'>
                  {t(
                    'Only models allowed by the parent and covered by the active route can be sold.'
                  )}
                </p>
                {scope !== 'custom' && offerableList.length > 0 && (
                  <p className='text-sm'>
                    {t('Remove local restrictions')} ·{' '}
                    {offerableList.join(', ')}
                  </p>
                )}
              </TabsContent>
            )}
            <TabsContent
              value='reseller'
              keepMounted
              className={
                resellerMode === 'model'
                  ? 'flex min-h-0 flex-1 flex-col overflow-hidden pt-3'
                  : 'min-h-0 flex-1 overflow-y-auto pt-3'
              }
            >
              {org && resellerMode === 'model' ? (
                <ResellerModelPicker
                  key={org.id}
                  org={org}
                  onDraftChange={setPickerDraft}
                />
              ) : (
                /* Top to bottom: upstream channels → offerable models → wholesale. */
                <div className='flex flex-col gap-5'>
                  {org && (
                    <section className='flex flex-col gap-2'>
                      <span className='text-sm font-medium'>
                        {t('1. Upstream channels')}
                      </span>
                      <RoutingPanel
                        org={org}
                        offerableModels={offerableList}
                        onCoverageChange={(c, n, p) => {
                          setCovered(c)
                          setBoundCount(n)
                          setBoundProviders(p)
                        }}
                        embedded
                        onDraftChange={setChannelDraft}
                        middle={
                          <section className='flex flex-col gap-3'>
                            <ChannelPricingFields
                              initial={org.wholesale_ratios ?? {}}
                              offerableList={offerableList}
                              setAllowedModels={setAllowedModels}
                              boundCount={boundCount}
                              covered={covered}
                              boundProviders={boundProviders}
                              uncovered={uncovered}
                              onRates={(rates, valid) => {
                                setWholesaleRatios(rates)
                                setWholesaleValid(valid)
                              }}
                            />
                          </section>
                        }
                      />
                    </section>
                  )}
                </div>
              )}
            </TabsContent>
          </Tabs>
        ) : (
          <div className='flex flex-col gap-3'>
            <OrganizationSettings {...settings} />
          </div>
        )}
        <DialogFooter className='gap-2'>
          {isReseller && (
            <span className='text-muted-foreground mr-auto self-center text-xs'>
              {t('Only changes in this tab will be saved.')}
            </span>
          )}
          <Button
            variant='outline'
            onClick={props.onClose}
            disabled={mutation.isPending}
          >
            {t('Cancel')}
          </Button>
          {wouldClearAllowlist && (
            <span className='text-destructive mr-auto self-center text-xs'>
              {t('Select at least one model. An empty list allows all models.')}
            </span>
          )}
          {!pickerPending && coverageBlocked && (
            <span className='text-destructive mr-auto self-center text-xs'>
              {useModelPicker &&
                t('{{count}} selected models have no upstream channel.', {
                  count: pickerDraft.uncoveredModels.length,
                })}
              {!useModelPicker &&
                boundCount === 0 &&
                t('Bind an upstream channel before saving.')}
              {!useModelPicker &&
                boundCount !== 0 &&
                t(
                  '{{count}} offerable models are not served by any bound channel.',
                  {
                    count: uncovered.length,
                  }
                )}
            </span>
          )}
          <Button
            onClick={() => {
              if (editingRoute || tab === 'scope') {
                review.mutate()
                return
              }
              mutation.mutate(draftFields())
            }}
            disabled={
              review.isPending ||
              (tab === 'basics' && !name.trim()) ||
              (tab === 'scope' &&
                scope === 'custom' &&
                !offerableList.length) ||
              (editingRoute &&
                (useModelPicker ? !pickerDraft.valid : !wholesaleValid)) ||
              pickerPending ||
              wouldClearAllowlist ||
              coverageBlocked ||
              mutation.isPending
            }
            className='gap-1.5'
          >
            {mutation.isPending && <Loader2 className='h-4 w-4 animate-spin' />}
            {t('Save')}
          </Button>
        </DialogFooter>
      </DialogContent>
      {org && review.data?.id === org.id && (
        <ImpactDialog
          data={review.data.impact}
          stale={
            review.data.fields.config_version !==
            review.data.impact.config_version
          }
          cancel={review.reset}
          refresh={() => {
            for (const key of [
              'admin-reseller-model-upstreams',
              'reseller-routing',
            ])
              void queryClient.invalidateQueries({ queryKey: [key, org.id] })
            review.reset()
            props.onSaved()
            props.onClose()
          }}
          save={() => {
            const draft = review.data!
            review.reset()
            mutation.mutate({
              ...draft.fields,
              confirmed_sources: Object.fromEntries(
                [
                  ...(draft.impact.added ?? []),
                  ...(draft.impact.repriced ?? []).filter(
                    (name) =>
                      draft.impact.prices[name]?.[0] !==
                      draft.impact.prices[name]?.[1]
                  ),
                ]
                  .map((name) => name.toLowerCase())
                  .filter((key) => draft.impact.sources?.[key])
                  .map((key) => [key, draft.impact.sources![key]])
              ),
            })
          }}
        />
      )}
    </Dialog>
  )
}

function ChannelPricingFields({
  initial,
  offerableList,
  setAllowedModels,
  boundCount,
  covered,
  boundProviders,
  uncovered,
  onRates,
}: {
  initial: Record<string, number>
  offerableList: string[]
  setAllowedModels: (value: string) => void
  boundCount: number
  covered: string[]
  boundProviders: Map<string, string[]>
  uncovered: string[]
  onRates: (rates: Record<string, number>, valid: boolean) => void
}) {
  const { t } = useTranslation()
  const [offerableDialogOpen, setOfferableDialogOpen] = useState(false)
  // Catalog for the offerable-models picker: every model an enabled channel
  // serves, labelled with the channels (and providers) serving it.
  const summariesQuery = useQuery({
    queryKey: ['channel-model-summaries'],
    queryFn: getChannelModelSummaries,
    enabled: offerableDialogOpen && boundCount === 0,
    staleTime: 60_000,
  })
  const modelCatalog = (() => {
    const names = new Map<string, string>()
    const providers = new Map<string, string[]>()
    for (const ch of summariesQuery.data ?? []) {
      const label = `${ch.name} · ${getChannelTypeConfig(ch.type).name}`
      for (const m of ch.models) {
        names.set(m.toLowerCase(), m)
        const list = providers.get(m) ?? []
        list.push(label)
        providers.set(m, list)
      }
    }
    return {
      list: Array.from(names.values()).sort((a, b) => a.localeCompare(b)),
      providers,
    }
  })()
  return (
    <>
      <Field label={t('2. Offerable models (blank = all)')}>
        <div className='bg-muted/30 flex flex-wrap items-center justify-between gap-2 rounded-md border px-3 py-2'>
          <div className='flex min-w-0 flex-1 flex-wrap items-center gap-1.5'>
            {offerableList.length === 0 ? (
              <span className='text-muted-foreground text-xs'>
                {t('All models')}
              </span>
            ) : (
              <>
                <span className='text-xs font-medium tabular-nums'>
                  {t('{{count}} models', { count: offerableList.length })}
                </span>
                {offerableList.slice(0, 5).map((m) => (
                  <Badge
                    key={m}
                    variant='secondary'
                    className='font-mono text-[11px]'
                  >
                    {m}
                  </Badge>
                ))}
                {offerableList.length > 5 && (
                  <span className='text-muted-foreground text-xs'>
                    +{offerableList.length - 5}
                  </span>
                )}
              </>
            )}
          </div>
          <Button
            type='button'
            size='sm'
            variant='outline'
            onClick={() => setOfferableDialogOpen(true)}
          >
            {t('Select offerable models')}
          </Button>
        </div>
        <Dialog
          open={offerableDialogOpen}
          onOpenChange={setOfferableDialogOpen}
        >
          <DialogContent className='flex max-h-[85vh] w-[95vw] max-w-3xl flex-col overflow-hidden'>
            <DialogHeader>
              <DialogTitle>
                {t('2. Offerable models (blank = all)')}
              </DialogTitle>
            </DialogHeader>
            <div className='min-h-0 flex-1 overflow-y-auto py-1'>
              <ModelMultiPicker
                value={offerableList}
                onChange={(next) => setAllowedModels(next.join('\n'))}
                catalog={boundCount > 0 ? covered : modelCatalog.list}
                providers={
                  boundCount > 0 ? boundProviders : modelCatalog.providers
                }
                loading={summariesQuery.isLoading}
                allowCustom
              />
            </div>
            <DialogFooter>
              <Button
                type='button'
                onClick={() => setOfferableDialogOpen(false)}
              >
                {t('Done')}
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
        {/* Live coverage against the bound channels above. */}
        {offerableList.length > 0 &&
          (boundCount === 0 ? (
            <span className='text-destructive text-xs'>
              {t(
                'Bind at least one upstream channel above; offerable models cannot be saved without a channel that serves them.'
              )}
            </span>
          ) : uncovered.length > 0 ? (
            <div className='flex flex-wrap items-center gap-1 text-xs'>
              <span className='text-destructive'>
                {t('Cannot save: not served by any bound channel')}:
              </span>
              {uncovered.map((m) => (
                <Badge
                  key={m}
                  variant='destructive'
                  className='font-mono text-[11px]'
                >
                  {m}
                </Badge>
              ))}
            </div>
          ) : (
            <span className='text-xs text-emerald-600 dark:text-emerald-400'>
              {t('All offerable models are served by a bound channel.')}
            </span>
          ))}
      </Field>
      <Field label={t('3. Per-model wholesale ratios (blank = no discount)')}>
        <ModelRatioRows
          initial={initial}
          tokens={offerableList}
          maxRatio={2}
          onChange={onRates}
        />
        <span className='text-muted-foreground text-xs'>
          {t(
            'Enter 85 for 85% of list price. An exact model price overrides a prefix.'
          )}
        </span>
      </Field>
    </>
  )
}
