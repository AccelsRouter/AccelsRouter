// ratioForModel mirrors the backend matcher (model/reseller.go discountRatioFor):
// an exact model-name key wins over any prefix; among prefixes the longest wins;
// Use the default purchase rate (*) or 1.0 when nothing matches. Case-insensitive.
export function ratioForModel(
  name: string,
  map: Record<string, number>
): number {
  const n = name.trim().toLowerCase()
  if (!n) return 1
  const fallback = map['*']
  let best = fallback > 0 && fallback <= 2 ? fallback : 1
  let bestLen = -1
  for (const [token, ratio] of Object.entries(map)) {
    if (!token || token === '*' || !(ratio > 0 && ratio <= 2)) continue
    if (n.startsWith(token) && token.length > bestLen) {
      best = ratio
      bestLen = token.length
    }
  }
  return best
}
