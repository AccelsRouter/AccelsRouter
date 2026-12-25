// Same precedence as ParseWholesaleRatios and WholesaleRatioFor.
export function ratioForModel(
  name: string,
  map: Record<string, number>
): number {
  const n = name.trim().toLowerCase()
  if (!n) return 1
  const exact = map['=' + n]
  if (exact > 0 && exact <= 2) return exact
  let best = 1
  let length = -1
  for (const [raw, rate] of Object.entries(map)) {
    const token = raw.trim().toLowerCase()
    if (!token || !(rate > 0 && rate <= 2)) continue
    if (token === '*' && length < 0) best = rate
    if (token !== '*' && n.startsWith(token) && token.length > length) {
      best = rate
      length = token.length
    }
  }
  return best
}
// Match the server's exact source override; other sources keep the model price.
export function sourceRateKey(model: string, source: string): string {
  return '~source/' + source + '/' + model.trim().toLowerCase()
}

export function sourceRateModel(key: string) {
  return key.replace(/^~source\/[^/]+\//, '').toLowerCase()
}

export function ratioForSource(
  model: string,
  source: string,
  rates: Record<string, number>
): number {
  if (source) {
    const exact = rates['=' + sourceRateKey(model, source)]
    if (exact > 0 && exact <= 2) return exact
  }
  return ratioForModel(model, rates)
}

export function applyWholesalePatch(
  rates: Record<string, number>,
  patch: Record<string, number>
): Record<string, number> {
  const next = { ...rates }
  for (const [key, pct] of Object.entries(patch)) {
    if (pct === 0) delete next['=' + key]
    else next['=' + key] = pct / 100
  }
  return next
}

export function seriesFloor(
  token: string,
  catalog: string[],
  rates: Record<string, number>
): number {
  const prefix = token.trim().toLowerCase()
  let floor = 0
  for (const name of catalog)
    if (name.trim().toLowerCase().startsWith(prefix))
      floor = Math.max(floor, ratioForModel(name, rates))
  return floor || ratioForModel(token, rates)
}

// Form values are whole percentages. API ratios have two decimal places.
// Preserve historical precision on display, without rounding an edit into a valid rate.
export function percentInput(ratio: number): string {
  return String(Number((ratio * 100).toFixed(8)))
}

export function parseRatePercent(input: string): number {
  const raw = input.trim()
  const percent = Number(raw)
  return /^\d+$/.test(raw) && percent >= 1 && percent <= 200
    ? percent / 100
    : Number.NaN
}
