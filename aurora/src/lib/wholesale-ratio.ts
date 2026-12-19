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
