export function matchesSource(filter: string, sources: string[] = ['']) {
  if (filter === 'all') return true
  if (filter === 'mixed') return sources.length > 1
  return sources.includes(filter)
}
