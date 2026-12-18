// ratioForModel mirrors the backend matcher (model/reseller.go discountRatioFor):
// an exact model-name key wins over any prefix; among prefixes the longest wins;
// Use the default purchase rate (*) or 1.0 when nothing matches. Case-insensitive.
export function ratioForModel(
  name: string,
  map: Record<string, number>
): number {
  const n = name.trim().toLowerCase()
  if (!n) return 1
  if (Object.hasOwn(map, n)) return map[n]
  let best = map['*'] ?? 1
  let bestLen = -1
  for (const [token, ratio] of Object.entries(map)) {
    if (n.startsWith(token) && token.length > bestLen) {
      best = ratio
      bestLen = token.length
    }
  }
  return best
}
