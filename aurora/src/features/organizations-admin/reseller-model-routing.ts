import { matchesSource } from '../../lib/distributor-sources'
import { ratioForModel } from '../../lib/wholesale-ratio'
import type {
  ResellerModelCatalogItem,
  ResellerRoutingRule,
  ResellerUpstreamOffer,
} from './types'

export function initialChannels(offers: ResellerUpstreamOffer[]): number[] {
  const bound = offers.filter((u) => u.bound)
  const pins = bound.filter((u) => u.exclusive)
  // Decide exclusivity before pruning, or a removed pin silently changes supplier.
  return (pins.length ? pins : bound)
    .filter((u) => !u.model_missing)
    .sort((a, b) => (b.priority ?? -1) - (a.priority ?? -1))
    .map((u) => u.channel_id)
}

export function selectedRouting(
  models: Pick<ResellerModelCatalogItem, 'model_name' | 'upstreams'>[],
  selected: Record<string, boolean>,
  channels: Record<string, number[]>
) {
  const channelSet = new Set<number>()
  const rules: ResellerRoutingRule[] = []
  const uncoveredModels: string[] = []
  for (const { model_name: model, upstreams } of models) {
    if (!selected[model]) continue
    const listed = new Set(
      upstreams.filter((u) => !u.model_missing).map((u) => u.channel_id)
    )
    const chosen = (channels[model] ?? []).filter((id) => listed.has(id))
    if (
      !upstreams.some(
        (u) =>
          chosen.includes(u.channel_id) &&
          u.channel_status === 1 &&
          !u.model_missing
      )
    ) {
      uncoveredModels.push(model)
    }
    chosen.forEach((channel_id, index) => {
      channelSet.add(channel_id)
      rules.push({
        model,
        channel_id,
        priority: Math.max(0, 50 - index),
        weight: 0,
        exclusive: true,
      })
    })
  }
  return { channelIds: Array.from(channelSet), rules, uncoveredModels }
}

// With fallback enabled, only the server can check the customer's original
// group. A private-channel gap must still be shown in the preview.
export function needsBoundChannel(
  fallback: boolean,
  uncovered: string[],
  selected: number,
  bound: number
) {
  return !fallback && (uncovered.length > 0 || (selected > 0 && bound === 0))
}

export function defaultChannels(
  offers: ResellerUpstreamOffer[],
  source: string
) {
  const usable = offers.filter(
    (u) => u.channel_status === 1 && !u.model_missing
  )
  const bound = usable.filter((u) => u.bound)
  if (bound.length) return initialChannels(bound)
  if (source === 'mixed') return usable.map((u) => u.channel_id)
  const match = usable.find((u) => matchesSource(source, u.sources))
  return match ? [match.channel_id] : []
}

export function supplierCost(
  offers: ResellerUpstreamOffer[],
  chosen: number[],
  source?: string
) {
  const prices = offers
    .filter(
      (u) =>
        u.channel_status === 1 &&
        !u.model_missing &&
        chosen.includes(u.channel_id)
    )
    .flatMap((u) =>
      u.terms
        ? u.terms
            .filter((row) => source == null || row.source === source)
            .map((row) => row.discount_pct)
        : source == null || (u.sources ?? [u.source ?? '']).includes(source)
          ? [u.discount_pct]
          : []
    )
  const known = prices.filter((pct): pct is number => pct != null)
  const missing = known.length !== prices.length || !prices.length
  const highest = known.length ? Math.max(...known) : 0
  return { highest, missing, base: missing ? Math.max(100, highest) : highest }
}

// Preserve hidden rows and never collapse a multi-source selection to one.
export function cheapestChannels(
  visible: Pick<ResellerModelCatalogItem, 'model_name' | 'upstreams'>[],
  selected: Record<string, boolean>,
  previous: Record<string, number[]>,
  source: string
) {
  const next = { ...previous }
  if (source === 'mixed') return next
  for (const item of visible) {
    if (!selected[item.model_name]) continue
    const candidates = item.upstreams.filter(
      (u) =>
        u.channel_status === 1 &&
        !u.model_missing &&
        matchesSource(source, u.sources)
    )
    let best: number | undefined
    let minimum = Infinity
    for (const candidate of candidates) {
      const cost = supplierCost([candidate], [candidate.channel_id])
      if (!cost.missing && cost.highest < minimum) {
        minimum = cost.highest
        best = candidate.channel_id
      }
    }
    if (best != null) next[item.model_name] = [best]
  }
  return next
}

export function offerSources(
  offers: ResellerUpstreamOffer[],
  chosen: number[] = []
) {
  const sources = new Set<string>()
  for (const offer of offers) {
    if (
      offer.channel_status !== 1 ||
      offer.model_missing ||
      (chosen.length && !chosen.includes(offer.channel_id))
    )
      continue
    for (const source of offer.sources ?? ['']) sources.add(source)
  }
  return sources.size ? [...sources] : ['']
}

// A plain key may price a whole prefix. Batch edits only target exact models.
export function applyModelRates(
  previous: Record<string, number>,
  selected: string[],
  rates: Record<string, number>
) {
  const next = { ...previous }
  for (const name of selected) {
    const key = name.toLowerCase()
    const exact = '=' + key
    const value = rates[name]
    if (value === (previous[exact] ?? previous[key])) continue
    if (value != null) next[exact] = value
    else if (previous[exact] != null) delete next[exact]
    else {
      // Clearing a legacy prefix on a single row must not reset sibling models.
      const inherited = { ...previous }
      delete inherited[key]
      next[exact] = ratioForModel(name, inherited)
    }
  }
  for (const [key, value] of Object.entries(rates)) {
    if (!key.startsWith('~source/')) continue
    const separator = key.indexOf('/', '~source/'.length)
    if (separator < 0) continue
    const model = key.slice(separator + 1)
    if (!selected.some((name) => name.toLowerCase() === model)) continue
    const exact = '=' + key
    if (value === 0) delete next[exact]
    else next[exact] = value
  }
  return next
}
