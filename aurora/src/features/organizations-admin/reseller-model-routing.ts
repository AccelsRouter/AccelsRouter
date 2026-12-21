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
