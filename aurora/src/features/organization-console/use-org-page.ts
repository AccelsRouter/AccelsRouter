import { useQuery } from '@tanstack/react-query'
import type { PagedResponse } from './types'

// Callers identify the endpoint, customer and filters in scope. Never display
// a previous customer's records while the newly selected scope loads.
export function useOrgPage<T>(
  scope: readonly unknown[],
  fetchPage: (params: {
    page: number
    pageSize: number
  }) => Promise<PagedResponse<T>>,
  page: number,
  pageSize: number,
  enabled = true
) {
  const params = { page, pageSize }
  return useQuery<PagedResponse<T>>({
    queryKey: [...scope, params],
    queryFn: fetchPage.bind(null, params),
    enabled,
    placeholderData: (previous, query) =>
      query &&
      query.queryKey.length === scope.length + 1 &&
      scope.every((key, i) => key === query.queryKey[i])
        ? previous
        : undefined,
  })
}
