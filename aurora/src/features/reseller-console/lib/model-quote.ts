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
import {
  parseRatePercent,
  percentInput,
  ratioForSource,
  sourceRateKey,
} from '@/lib/wholesale-ratio'

type Rates = Record<string, number>
// null explicitly withdraws a model. Empty input on an enabled model is unfinished.
export type Draft = Record<string, string | null>

export function modelQuote(
  name: string,
  sources: string[],
  costs: Rates,
  rates: Rates,
  wasEnabled: boolean,
  byModel: boolean,
  draft: Draft
) {
  const patch: Rates = Object.create(null)
  const edited = Object.hasOwn(draft, name)
  const enabled = !byModel || (edited ? draft[name] !== null : wasEnabled)
  const current = ratioForSource(name, '', rates)
  const input = edited
    ? draft[name]
    : rates['=' + name]
      ? percentInput(current)
      : ''
  const inherit = !byModel && input === ''
  const fallback =
    (!enabled || inherit) && rates['=' + name]
      ? ratioForSource(
          name,
          '',
          Object.fromEntries(
            Object.entries(rates).filter(([k]) => k !== '=' + name)
          )
        )
      : current
  const next = !edited
    ? current
    : enabled && !inherit
      ? parseRatePercent(input ?? '')
      : fallback
  if (edited) {
    if (!enabled || inherit) {
      if (rates['=' + name]) patch[name] = 0
    } else if (next !== rates['=' + name]) patch[name] = Number(input)
  }
  const cost = ratioForSource(name, '', costs)
  const parts = sources.filter(Boolean).map((source) => {
    const key = sourceRateKey(name, source)
    const old = rates['=' + key]
    const sourceEdited = enabled && Object.hasOwn(draft, key)
    const value = sourceEdited
      ? (draft[key] ?? '')
      : old
        ? percentInput(old)
        : ''
    const price =
      sourceEdited && value ? parseRatePercent(value) : value ? old : next
    if (sourceEdited && (value ? price !== old : !!old))
      patch[key] = Number(value)
    return {
      key,
      source,
      value,
      price,
      cost: ratioForSource(name, source, costs),
      current: old || current,
    }
  })
  const all = [
    { key: name, price: next, cost, current, value: input },
    ...parts,
  ]
  const changes = all.filter((p) => Object.hasOwn(patch, p.key))
  const dirty = changes.length > 0
  const invalid = all.some((p) => !Number.isFinite(p.price))
  const below = (enabled || dirty) && all.some((p) => p.price < p.cost)
  const floor = Math.max(
    cost,
    ...parts.filter((p) => !p.value).map((p) => p.cost)
  )
  const margin = Math.min(
    ...all.map((p) => (100 * (p.price - p.cost)) / p.price)
  )
  const basePending = Object.hasOwn(patch, name) && next > current
  const approvals = changes.filter(
    (p) =>
      p.price > p.current ||
      (basePending && p.key !== name && patch[p.key] === 0)
  ).length
  return {
    name,
    enabled,
    wasEnabled,
    input: input ?? '',
    current,
    next,
    fallback,
    parts,
    patch,
    dirty,
    invalid,
    below,
    margin,
    approvals,
    immediate: changes.length - approvals,
    floor: Math.ceil(floor * 100 - 1e-8),
    cost: Math.max(cost, ...parts.map((p) => p.cost)),
    sources,
    byModel,
  }
}
