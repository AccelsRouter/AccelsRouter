/*
Admin-only "Upstream routing" panel for a RESELLER organization, embedded as a
tab of the edit dialog: bind the upstream channels its customers may be routed
through, toggle fallback to the platform pool and sticky (cache-preserving)
affinity, and edit the per-model priority/weight matrix. Binding channels is
the intent: routing applies as soon as it is saved. The system-wide emergency
switch (ResellerRoutingEnabled, on by default) is surfaced here only while it
is off, with a re-enable action. Upstream channels are never shown to the
reseller itself.

Coverage is computed live in the browser from the bound channels' model lists
(no server round trip): the panel shows which offerable models are served /
unserved and reports the served set upward so the pricing tab can flag
offerable models that no bound channel provides. The server still validates
on save.
*/
import { useEffect, useMemo, useState, type ReactNode } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ListPlus, Loader2, Plus, Search, Trash2, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { useAuthStore } from '@/stores/auth-store'
import { handleServerError } from '@/lib/handle-server-error'
import { modelMatchesToken } from '@/lib/model-match'
import { ROLE } from '@/lib/roles'
import { useStatus } from '@/hooks/use-status'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { getChannelTypeConfig } from '@/features/channels/lib/channel-type-config'
import { updateSystemOption } from '@/features/system-settings/api'
import {
  getResellerRouting,
  listResellerRoutingChannels,
  setResellerRouting,
} from './api'
import type {
  ResellerRouting,
  RoutingDraft,
  Organization,
  ResellerRoutingChannel,
  ResellerRoutingRule,
} from './types'

// One editable matrix cell. Strings so the inputs can be blank; a blank
// priority means "no rule, keep the channel's own priority/weight".
type Cell = { priority: string; weight: string; exclusive?: boolean }
type Matrix = Record<string, Record<number, Cell>>

function matrixFromRules(rules: ResellerRoutingRule[]): Matrix {
  const m: Matrix = {}
  for (const r of rules) {
    m[r.model] ??= {}
    // A saved rule always carries a concrete weight (a blank weight is written
    // as 0), so echo it as-is — hiding 0 made a just-saved row look blank.
    m[r.model][r.channel_id] = {
      priority: String(r.priority),
      weight: String(r.weight),
      ...(r.exclusive ? { exclusive: true } : {}),
    }
  }
  return m
}

// Server-side bounds (model.ValidateResellerRouting): priority is a rank
// 0..50, weight a relative share 0..10.
export const MAX_ROUTING_PRIORITY = 50
export const MAX_ROUTING_WEIGHT = 10
const clampPriority = (n: number) =>
  Math.min(MAX_ROUTING_PRIORITY, Math.max(0, Math.trunc(n)))
const clampWeight = (n: number) =>
  Math.min(MAX_ROUTING_WEIGHT, Math.max(0, Math.trunc(n)))

function rulesFromMatrix(
  matrix: Matrix,
  boundIds: number[]
): ResellerRoutingRule[] {
  const out: ResellerRoutingRule[] = []
  for (const [model, cells] of Object.entries(matrix)) {
    for (const id of boundIds) {
      const cell = cells[id]
      if (!cell || cell.priority.trim() === '') continue
      const priority = Number(cell.priority)
      const weight = cell.weight.trim() === '' ? 0 : Number(cell.weight)
      if (!Number.isFinite(priority) || !Number.isFinite(weight)) continue
      out.push({
        model,
        channel_id: id,
        priority: clampPriority(priority),
        weight: clampWeight(weight),
        ...(cell.exclusive ? { exclusive: true } : {}),
      })
    }
  }
  return out
}

type RoutingPanelProps = {
  org: Organization
  // The reseller's offerable models as currently edited in the pricing tab
  // (empty = unrestricted). Drives the live served/unserved lists.
  offerableModels: string[]
  // Reports the union of the bound channels' models (and how many channels
  // are bound) whenever it changes, so the parent can flag unserved
  // offerable models outside this panel.
  // `providers` labels each served model with the bound channels serving it,
  // so the parent's picker never names a channel that is not bound.
  onCoverageChange?: (
    covered: string[],
    boundCount: number,
    providers: Map<string, string[]>
  ) => void
  embedded?: boolean
  onDraftChange?: (draft: RoutingDraft | null) => void
  // Rendered between channel binding and the priority matrix, so the parent
  // can place the offerable-model and discount editors there: channels →
  // models → discounts → matrix (the matrix only lists offerable models).
  middle?: ReactNode
}
export function RoutingPanel(props: RoutingPanelProps) {
  const org = props.org
  const routingQuery = useQuery({
    queryKey: ['reseller-routing', org.id],
    queryFn: () => getResellerRouting(org.id),
  })
  const channelsQuery = useQuery({
    queryKey: ['reseller-routing-channels', org.id],
    queryFn: () => listResellerRoutingChannels(org.id),
    staleTime: 60_000,
  })

  if (!routingQuery.data) {
    if (routingQuery.isError)
      return <ErrorState onRetry={() => void routingQuery.refetch()} />
    return <LoadingState />
  }
  return (
    <RoutingEditor
      key={org.id}
      {...props}
      cfg={routingQuery.data}
      channelsQuery={channelsQuery}
    />
  )
}

function RoutingEditor(
  props: RoutingPanelProps & {
    cfg: ResellerRouting
    channelsQuery: import('@tanstack/react-query').UseQueryResult<
      ResellerRoutingChannel[]
    >
  }
) {
  const { cfg, channelsQuery } = props

  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const org = props.org
  const { status } = useStatus()
  // Flipping the system option is a root-only API; admins only see the notice.
  const isSuperAdmin =
    useAuthStore((s) => s.auth.user?.role ?? 0) >= ROLE.SUPER_ADMIN
  // Explicitly false only: an absent flag (older status payload) must not read
  // as "disabled".
  const globallyDisabled = status?.reseller_routing_enabled === false

  const [channelIds, setChannelIds] = useState<number[]>(cfg.channel_ids ?? [])
  const [fallback, setFallback] = useState(cfg.fallback)
  const [affinity, setAffinity] = useState(!cfg.affinity_off)
  const [matrix, setMatrix] = useState<Matrix>(() =>
    matrixFromRules(cfg.rules ?? [])
  )
  const [newModel, setNewModel] = useState('')
  // Inline model picker (search + multi-select over the effective models).
  // Deliberately not a nested dialog/popover: overlays inside this dialog have
  // repeatedly been dismissed by Base UI's outside-press handling.
  const [pickerOpen, setPickerOpen] = useState(false)
  const [pickerQuery, setPickerQuery] = useState('')
  const [pickerSelected, setPickerSelected] = useState<string[]>([])

  const channelById = useMemo(() => {
    const m = new Map<number, ResellerRoutingChannel>()
    for (const ch of channelsQuery.data ?? []) m.set(ch.id, ch)
    return m
  }, [channelsQuery.data])

  const boundSorted = useMemo(
    () => [...channelIds].sort((a, b) => a - b),
    [channelIds]
  )
  const modelRows = useMemo(() => Object.keys(matrix).sort(), [matrix])

  // Live coverage: the union of the bound channels' models, and how the
  // offerable list splits against it. Case-insensitive; the server's own check
  // on save stays authoritative.
  const { covered, boundProviders } = useMemo(() => {
    const exclusiveByModel = new Map<string, Set<number>>()
    for (const [ruleModel, cells] of Object.entries(matrix)) {
      const lower = ruleModel.trim().toLowerCase()
      if (!lower) continue
      for (const id of channelIds) {
        const cell = cells[id]
        if (cell?.exclusive && cell.priority.trim() !== '') {
          let pinned = exclusiveByModel.get(lower)
          if (!pinned) {
            pinned = new Set<number>()
            exclusiveByModel.set(lower, pinned)
          }
          pinned.add(id)
        }
      }
    }
    const set = new Set<string>()
    const providers = new Map<string, string[]>()
    for (const id of channelIds) {
      const ch = channelById.get(id)
      if (!ch) continue
      const label = `${ch.name} · ${getChannelTypeConfig(ch.type).name}`
      for (const m of ch.models) {
        const pinned = exclusiveByModel.get(m.trim().toLowerCase())
        if (pinned && !pinned.has(id)) continue
        set.add(m)
        providers.set(m, [...(providers.get(m) ?? []), label])
      }
    }
    return { covered: [...set].sort(), boundProviders: providers }
  }, [channelIds, channelById, matrix])
  const coveredKey = covered.join('\n')
  // Report only once the channel catalog is in: before that the union is
  // empty while channels are already bound, which would read as "nothing
  // served" and make the parent drop every offerable model.
  const channelsLoaded = channelsQuery.data !== undefined
  useEffect(() => {
    if (!channelsLoaded) return
    props.onCoverageChange?.(covered, channelIds.length, boundProviders)
    // Depend on the joined key so an identical set does not re-fire.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [coveredKey, channelIds.length, channelsLoaded])

  const { effective, uncovered } = useMemo(() => {
    if (props.offerableModels.length === 0) {
      return { effective: covered, uncovered: [] as string[] }
    }
    // Effective = served models the offerable list admits (a prefix entry
    // expands to every served model under it); uncovered = entries that admit
    // no served model.
    const eff = covered.filter((m) =>
      props.offerableModels.some((e) => modelMatchesToken(e, m))
    )
    const unc = props.offerableModels.filter(
      (e) => !covered.some((m) => modelMatchesToken(e, m))
    )
    return { effective: eff, uncovered: unc }
  }, [covered, props.offerableModels])

  const saveRouting = async () => {
    await setResellerRouting(org.id, {
      config_version: org.config_version,
      channel_ids: channelIds,
      rules: rulesFromMatrix(matrix, channelIds),
      fallback,
      affinity_off: !affinity,
    })
    queryClient.invalidateQueries({ queryKey: ['reseller-routing', org.id] })
  }
  const saveMutation = useMutation({
    mutationFn: saveRouting,
    onSuccess: () => toast.success(t('Saved')),
    onError: (e) => handleServerError(e),
  })
  const publish = props.onDraftChange
  useEffect(() => {
    if (!publish) return
    if (!channelsLoaded) {
      publish(null)
      return
    }
    publish({
      channel_ids: channelIds,
      rules: rulesFromMatrix(matrix, channelIds),
      fallback,
      affinity_off: !affinity,
    })
    return () => publish(null)
  }, [publish, channelsLoaded, channelIds, matrix, fallback, affinity])

  const switchMutation = useMutation({
    mutationFn: (next: boolean) =>
      updateSystemOption({ key: 'ResellerRoutingEnabled', value: next }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ['status'] }),
    onError: (e) => handleServerError(e),
  })

  // A new matrix cell starts from the channel's own current priority/weight,
  // so the admin sees and edits real numbers instead of blanks.
  const defaultCell = (id: number): Cell => {
    const ch = channelById.get(id)
    return {
      priority: String(clampPriority(ch?.priority ?? 0)),
      weight: String(clampWeight(ch?.weight ?? 0)),
    }
  }

  const toggleChannel = (id: number, on: boolean) => {
    setChannelIds((prev) =>
      on
        ? prev.includes(id)
          ? prev
          : [...prev, id]
        : prev.filter((x) => x !== id)
    )
    if (on) {
      // Rows that already exist get the newly bound channel's own values too.
      setMatrix((prev) => {
        const next: Matrix = {}
        for (const [model, cells] of Object.entries(prev)) {
          next[model] = cells[id] ? cells : { ...cells, [id]: defaultCell(id) }
        }
        return next
      })
    }
  }

  const addModelRow = (raw: string) => {
    const m = raw.trim().toLowerCase()
    if (!m || matrix[m]) return
    const cells: Record<number, Cell> = {}
    for (const id of channelIds) cells[id] = defaultCell(id)
    setMatrix((prev) => ({ ...prev, [m]: cells }))
  }

  const addRow = () => {
    addModelRow(newModel)
    setNewModel('')
  }

  // Picker rows: every effective model with the bound channels that serve it.
  // Typing filters by substring; prefix matches sort first so the first few
  // letters bring the intended models to the top.
  const pickerItems = useMemo(() => {
    const q = pickerQuery.trim().toLowerCase()
    const items = effective
      .map((model) => ({
        model,
        inMatrix: Boolean(matrix[model.toLowerCase()]),
        providers: boundSorted
          .filter((id) => channelById.get(id)?.models.includes(model))
          .map((id) => channelById.get(id)?.name ?? `#${id}`),
      }))
      .filter((i) => !q || i.model.toLowerCase().includes(q))
    if (q) {
      items.sort(
        (a, b) =>
          Number(b.model.toLowerCase().startsWith(q)) -
            Number(a.model.toLowerCase().startsWith(q)) ||
          a.model.localeCompare(b.model)
      )
    }
    return items
  }, [effective, matrix, boundSorted, channelById, pickerQuery])

  const togglePick = (model: string, on: boolean) =>
    setPickerSelected((prev) =>
      on
        ? prev.includes(model)
          ? prev
          : [...prev, model]
        : prev.filter((m) => m !== model)
    )

  const closePicker = () => {
    setPickerOpen(false)
    setPickerQuery('')
    setPickerSelected([])
  }

  const addPicked = () => {
    for (const m of pickerSelected) addModelRow(m)
    closePicker()
  }

  // Rename a matrix row in place — e.g. turn "glm-5-2" into the prefix
  // "glm-" after adding it from the effective-model chips. Cells move with
  // the row; an empty or duplicate name leaves the row unchanged.
  const renameRow = (from: string, rawTo: string) => {
    const to = rawTo.trim().toLowerCase()
    if (!to || to === from) return
    if (matrix[to]) {
      toast.error(t('"{{model}}" is already in the matrix', { model: to }))
      return
    }
    setMatrix((prev) => {
      const next: Matrix = {}
      for (const [k, v] of Object.entries(prev)) next[k === from ? to : k] = v
      return next
    })
  }

  const removeRow = (model: string) => {
    setMatrix((prev) => {
      const next = { ...prev }
      delete next[model]
      return next
    })
  }

  const setCell = (model: string, id: number, patch: Partial<Cell>) => {
    setMatrix((prev) => {
      const base: Cell = prev[model]?.[id] ?? { priority: '', weight: '' }
      return {
        ...prev,
        [model]: { ...prev[model], [id]: { ...base, ...patch } },
      }
    })
  }

  if (channelsQuery.isError && !channelsLoaded)
    return <ErrorState onRetry={() => void channelsQuery.refetch()} />
  const loading = channelsQuery.isLoading

  return (
    <div className='flex flex-col gap-5'>
      {/* Emergency state only: someone turned the system option off. In normal
          operation nothing is shown here — binding channels is the intent. */}
      {globallyDisabled && (
        <div className='border-destructive/40 bg-destructive/5 flex flex-wrap items-center justify-between gap-3 rounded-lg border p-3'>
          <span className='text-destructive text-xs'>
            {t(
              'Reseller routing is globally disabled (system option ResellerRoutingEnabled). Every reseller customer is on the platform pool until it is re-enabled.'
            )}
          </span>
          {isSuperAdmin && (
            <Button
              type='button'
              size='sm'
              variant='outline'
              className='h-8'
              disabled={switchMutation.isPending}
              onClick={() => switchMutation.mutate(true)}
            >
              {t('Re-enable reseller routing')}
            </Button>
          )}
        </div>
      )}

      {loading ? (
        <div className='flex h-32 items-center justify-center'>
          <Loader2 className='text-muted-foreground h-5 w-5 animate-spin' />
        </div>
      ) : (
        <>
          {/* Bound channels */}
          <section className='flex flex-col gap-2'>
            <span className='text-sm font-medium'>
              {t('Bound upstream channels')}
            </span>
            {(channelsQuery.data ?? []).length === 0 ? (
              <p className='text-muted-foreground text-xs'>
                {t('No enabled channels.')}
              </p>
            ) : (
              <div className='border-border/60 grid gap-1 rounded-md border p-2 sm:grid-cols-2'>
                {(channelsQuery.data ?? []).map((ch) => {
                  const on = channelIds.includes(ch.id)
                  return (
                    <label
                      key={ch.id}
                      className='hover:bg-muted/40 flex cursor-pointer items-center gap-2 rounded px-2 py-1.5 text-sm'
                    >
                      <Checkbox
                        checked={on}
                        onCheckedChange={(checked) =>
                          toggleChannel(ch.id, Boolean(checked))
                        }
                      />
                      <span className='truncate'>{ch.name}</span>
                      <span className='text-muted-foreground ml-auto shrink-0 text-xs tabular-nums'>
                        #{ch.id} ·{' '}
                        {t('{{count}} models', { count: ch.models.length })}
                      </span>
                    </label>
                  )
                })}
              </div>
            )}
            {channelIds.length === 0 && (
              <p className='text-muted-foreground text-xs'>
                {t(
                  "No channels bound — this reseller's customers use the platform pool."
                )}
              </p>
            )}
          </section>

          {/* Switches */}
          <section className='grid gap-3 sm:grid-cols-2'>
            <label className='border-border/60 flex items-start justify-between gap-3 rounded-md border p-3'>
              <span className='flex flex-col gap-0.5'>
                <span className='text-sm font-medium'>
                  {t('Fall back to the platform pool')}
                </span>
                <span className='text-muted-foreground text-xs'>
                  {t(
                    'Only when every bound channel is exhausted. Off = strict isolation.'
                  )}
                </span>
              </span>
              <Switch
                checked={fallback}
                onCheckedChange={(c) => setFallback(Boolean(c))}
              />
            </label>
            <label className='border-border/60 flex items-start justify-between gap-3 rounded-md border p-3'>
              <span className='flex flex-col gap-0.5'>
                <span className='text-sm font-medium'>
                  {t('Sticky upstream affinity')}
                </span>
                <span className='text-muted-foreground text-xs'>
                  {t(
                    'Same customer + model always uses the same upstream and key, preserving provider prompt caches.'
                  )}
                </span>
              </span>
              <Switch
                checked={affinity}
                onCheckedChange={(c) => setAffinity(Boolean(c))}
              />
            </label>
          </section>

          {props.middle}

          {/* Matrix */}
          <section className='flex flex-col gap-2'>
            <div className='flex flex-wrap items-end justify-between gap-2'>
              <div className='flex flex-col gap-0.5'>
                <span className='text-sm font-medium'>
                  {props.embedded
                    ? t('4. Per-model priority matrix')
                    : t('Per-model priority matrix')}
                </span>
                <div className='text-muted-foreground flex flex-col gap-0.5 text-xs'>
                  <span>
                    {t(
                      'Priority (0–50): the higher number is used first. A lower priority is tried only after every channel at the higher priority has failed.'
                    )}
                  </span>
                  <span>
                    {t(
                      'Weight (0–10): how traffic is shared among channels with the same priority (effective weight = weight + 10, so 0 still gets a share). With sticky affinity on, the share applies across customers while each customer stays on one channel.'
                    )}
                  </span>
                  <span>
                    {t(
                      "Blank = follow the channel's own value. New rows start from each channel's current priority and weight. Exact model name beats prefix."
                    )}
                  </span>
                </div>
              </div>
              <div className='flex items-center gap-2'>
                <Input
                  placeholder={t('Model name or prefix (e.g. claude-)')}
                  value={newModel}
                  onChange={(e) => setNewModel(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') {
                      e.preventDefault()
                      addRow()
                    }
                  }}
                  className='h-8 w-64 text-sm'
                />
                <Button
                  type='button'
                  size='sm'
                  variant='outline'
                  className='h-8 gap-1'
                  onClick={addRow}
                >
                  <Plus className='h-3.5 w-3.5' />
                  {t('Add')}
                </Button>
                <Button
                  type='button'
                  size='sm'
                  variant={pickerOpen ? 'secondary' : 'outline'}
                  className='h-8 gap-1'
                  disabled={boundSorted.length === 0}
                  onClick={() =>
                    pickerOpen ? closePicker() : setPickerOpen(true)
                  }
                >
                  <ListPlus className='h-3.5 w-3.5' />
                  {t('Pick models')}
                </Button>
              </div>
            </div>

            {/* Inline model picker: search + multi-select over effective models,
                each with the bound channels that serve it. */}
            {pickerOpen && (
              <div className='border-border/60 bg-muted/20 flex flex-col gap-2 rounded-md border p-3'>
                <div className='flex items-center gap-2'>
                  <div className='relative flex-1'>
                    <Search className='text-muted-foreground pointer-events-none absolute top-1/2 left-2 h-3.5 w-3.5 -translate-y-1/2' />
                    <Input
                      autoFocus
                      placeholder={t('Search models (type the first letters)')}
                      value={pickerQuery}
                      onChange={(e) => setPickerQuery(e.target.value)}
                      className='h-8 pl-7 text-sm'
                    />
                  </div>
                  <Button
                    type='button'
                    size='sm'
                    variant='ghost'
                    className='h-8'
                    disabled={pickerItems.every((i) => i.inMatrix)}
                    onClick={() =>
                      setPickerSelected(
                        pickerItems
                          .filter((i) => !i.inMatrix)
                          .map((i) => i.model)
                      )
                    }
                  >
                    {t('Select all matches')}
                  </Button>
                  <Button
                    type='button'
                    size='sm'
                    variant='ghost'
                    className='h-8 w-8 p-0'
                    aria-label={t('Close')}
                    onClick={closePicker}
                  >
                    <X className='h-3.5 w-3.5' />
                  </Button>
                </div>
                <div className='max-h-64 overflow-y-auto'>
                  {pickerItems.length === 0 ? (
                    <p className='text-muted-foreground px-1 py-2 text-xs'>
                      {(() => {
                        // Served by a bound channel but outside the offerable
                        // list: say so instead of a bare "no match".
                        const q = pickerQuery.trim().toLowerCase()
                        const outside = q
                          ? covered.filter(
                              (m) =>
                                m.toLowerCase().includes(q) &&
                                !effective.includes(m)
                            )
                          : []
                        return outside.length > 0
                          ? t(
                              '{{count}} matching models are served by a bound channel but are not offerable — add them under offerable models first.',
                              { count: outside.length }
                            )
                          : t('No matching models.')
                      })()}
                    </p>
                  ) : (
                    <ul className='divide-border/60 divide-y'>
                      {pickerItems.map((item) => (
                        <li key={item.model}>
                          <label
                            className={`flex items-center gap-2 px-1 py-1.5 text-sm ${
                              item.inMatrix
                                ? 'opacity-60'
                                : 'hover:bg-muted/40 cursor-pointer'
                            }`}
                          >
                            <Checkbox
                              checked={
                                item.inMatrix ||
                                pickerSelected.includes(item.model)
                              }
                              disabled={item.inMatrix}
                              onCheckedChange={(c) =>
                                togglePick(item.model, Boolean(c))
                              }
                            />
                            <span className='font-mono text-xs'>
                              {item.model}
                            </span>
                            {item.inMatrix && (
                              <Badge variant='outline' className='text-[10px]'>
                                {t('Already in matrix')}
                              </Badge>
                            )}
                            <span className='text-muted-foreground ml-auto truncate text-xs'>
                              {t('Providers')}: {item.providers.join(', ')}
                            </span>
                          </label>
                        </li>
                      ))}
                    </ul>
                  )}
                </div>
                <div className='flex items-center justify-end gap-2'>
                  <Button
                    type='button'
                    size='sm'
                    variant='outline'
                    className='h-8'
                    disabled={pickerSelected.length === 0}
                    onClick={() => setPickerSelected([])}
                  >
                    {t('Clear')}
                  </Button>
                  <Button
                    type='button'
                    size='sm'
                    className='h-8 gap-1'
                    disabled={pickerSelected.length === 0}
                    onClick={addPicked}
                  >
                    <ListPlus className='h-3.5 w-3.5' />
                    {t('Add selected ({{count}})', {
                      count: pickerSelected.length,
                    })}
                  </Button>
                </div>
              </div>
            )}

            {boundSorted.length === 0 ? (
              <p className='text-muted-foreground text-xs'>
                {t('Bind at least one channel to edit the matrix.')}
              </p>
            ) : modelRows.length === 0 ? (
              <p className='text-muted-foreground text-xs'>
                {t(
                  'No rules yet. Bound channels use their own priority and weight.'
                )}
              </p>
            ) : (
              <div className='border-border/60 overflow-x-auto rounded-md border'>
                <table className='w-full text-sm'>
                  <thead className='bg-muted/40 text-muted-foreground text-xs'>
                    <tr>
                      <th className='px-3 py-2 text-left font-medium'>
                        {t('Model')}
                      </th>
                      {boundSorted.map((id) => (
                        <th
                          key={id}
                          className='px-3 py-2 text-left font-medium'
                        >
                          <div className='flex flex-col'>
                            <span className='truncate'>
                              {channelById.get(id)?.name ?? `#${id}`}
                            </span>
                            <span className='text-[10px] font-normal opacity-70'>
                              {t('Priority')} / {t('Weight')}
                            </span>
                          </div>
                        </th>
                      ))}
                      <th className='w-10' />
                    </tr>
                  </thead>
                  <tbody className='divide-border/60 divide-y'>
                    {modelRows.map((model) => (
                      <tr key={model} className='hover:bg-muted/30'>
                        <td className='px-2 py-1.5'>
                          <Input
                            key={model}
                            defaultValue={model}
                            aria-label={t('Model name or prefix')}
                            title={t(
                              'Edit to a prefix (e.g. glm-) to cover a whole series'
                            )}
                            className='h-7 min-w-40 px-1.5 font-mono text-xs'
                            onBlur={(e) => renameRow(model, e.target.value)}
                            onKeyDown={(e) => {
                              if (e.key === 'Enter') e.currentTarget.blur()
                            }}
                          />
                        </td>
                        {boundSorted.map((id) => {
                          const cell = matrix[model]?.[id]
                          return (
                            <td key={id} className='px-2 py-1.5'>
                              <div className='flex gap-1'>
                                <Input
                                  type='number'
                                  min={0}
                                  max={MAX_ROUTING_PRIORITY}
                                  aria-label={t('Priority')}
                                  placeholder='—'
                                  value={cell?.priority ?? ''}
                                  onChange={(e) =>
                                    setCell(model, id, {
                                      priority: e.target.value,
                                    })
                                  }
                                  className='h-7 w-16 px-1.5 text-xs tabular-nums'
                                />
                                <Input
                                  type='number'
                                  min={0}
                                  max={MAX_ROUTING_WEIGHT}
                                  aria-label={t('Weight')}
                                  placeholder='—'
                                  value={cell?.weight ?? ''}
                                  onChange={(e) =>
                                    setCell(model, id, {
                                      weight: e.target.value,
                                    })
                                  }
                                  className='h-7 w-16 px-1.5 text-xs tabular-nums'
                                />
                              </div>
                            </td>
                          )
                        })}
                        <td className='px-1 py-1.5 text-right'>
                          <Button
                            type='button'
                            size='sm'
                            variant='ghost'
                            className='h-7 w-7 p-0'
                            aria-label={t('Remove')}
                            onClick={() => removeRow(model)}
                          >
                            <Trash2 className='h-3.5 w-3.5' />
                          </Button>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </section>

          {/* Live coverage: served / unserved offerable models */}
          <section className='grid gap-3 sm:grid-cols-2'>
            <div className='flex flex-col gap-1.5'>
              <Label className='text-xs'>
                {t('Effective models')}
                <span className='text-muted-foreground ml-1 font-normal'>
                  {t('Click a model to add it to the matrix.')}
                </span>
              </Label>
              <div className='flex flex-wrap gap-1'>
                {effective.length === 0 ? (
                  <span className='text-muted-foreground text-xs'>—</span>
                ) : (
                  effective.map((m) => (
                    <button
                      key={m}
                      type='button'
                      onClick={() => addModelRow(m)}
                      disabled={boundSorted.length === 0}
                      className='disabled:cursor-not-allowed disabled:opacity-60'
                    >
                      <Badge
                        variant='secondary'
                        className='cursor-pointer font-mono text-[11px] hover:opacity-80'
                      >
                        {m}
                      </Badge>
                    </button>
                  ))
                )}
              </div>
            </div>
            <div className='flex flex-col gap-1.5'>
              <Label className='text-xs'>
                {t('Offerable models with no bound channel')}
              </Label>
              <div className='flex flex-wrap gap-1'>
                {uncovered.length === 0 ? (
                  <span className='text-muted-foreground text-xs'>—</span>
                ) : (
                  uncovered.map((m) => (
                    <Badge
                      key={m}
                      variant='destructive'
                      className='font-mono text-[11px]'
                    >
                      {m}
                    </Badge>
                  ))
                )}
              </div>
            </div>
          </section>

          {!props.embedded && (
            <div className='flex justify-end'>
              <Button
                type='button'
                onClick={() => saveMutation.mutate()}
                disabled={saveMutation.isPending}
              >
                {saveMutation.isPending && (
                  <Loader2 className='mr-1.5 h-3.5 w-3.5 animate-spin' />
                )}
                {t('Save routing')}
              </Button>
            </div>
          )}
        </>
      )}
    </div>
  )
}
