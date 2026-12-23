import type { DistributionImpact } from './api'

type Preview = Pick<
  DistributionImpact,
  | 'selected'
  | 'routed'
  | 'allowed'
  | 'below'
  | 'added'
  | 'removed'
  | 'repriced'
  | 'costs'
  | 'rates'
  | 'source_prices'
> & { models: string[] | null }

// The server returns the whole catalog for the "All models" view. Only a
// selected model needs coverage, parent permission and price validation.
export function distributionPreviewRows(impact: Preview, changesOnly: boolean) {
  const selected = new Set(impact.selected)
  const allowed = new Set(impact.allowed)
  const routed = new Set(impact.routed)
  const below = new Set(impact.below)
  const changes = new Set([
    ...(impact.added ?? []),
    ...(impact.removed ?? []),
    ...(impact.repriced ?? []),
  ])
  const names = changesOnly
    ? new Set([...changes, ...selected])
    : (impact.models ?? [])
  const rows = []
  for (const name of names) {
    const chosen = selected.has(name)
    const cost = impact.costs?.[name.toLowerCase()]
    const rate = impact.rates?.[name]
    const missing = chosen && routed.has(name) && !!cost?.missing
    const prices = impact.source_prices?.[name]
    const lowRate =
      chosen &&
      routed.has(name) &&
      rate != null &&
      (cost?.by_source
        ? Object.entries(cost.by_source).some(
            ([source, max]) =>
              (prices?.[source]?.[1] ?? rate) * 100 + 1e-8 < max
          )
        : cost?.max != null &&
          Math.min(
            rate,
            ...Object.values(prices ?? {}).map(([, next]) => next)
          ) *
            100 +
            1e-8 <
            cost.max)
    const blocked = chosen && !allowed.has(name)
    const unavailable = chosen && !routed.has(name)
    const belowCost = chosen && below.has(name)
    if (
      changesOnly &&
      !changes.has(name) &&
      !missing &&
      !lowRate &&
      !blocked &&
      !unavailable &&
      !belowCost
    )
      continue
    rows.push({
      name,
      chosen,
      cost,
      missing,
      lowRate,
      blocked,
      unavailable,
      belowCost,
    })
  }
  return rows
}
