import { useQuery } from '@tanstack/react-query'
import { toIntlLocale } from '@/i18n/languages'
import { useTranslation } from 'react-i18next'
import { formatNumber } from '@/lib/format'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { getResellerModelUpstreams } from './api'

export function InheritancePreview(props: {
  id: number
  scope: string
  reset: boolean
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const query = useQuery({
    queryKey: ['admin-reseller-model-upstreams', props.id],
    queryFn: () => getResellerModelUpstreams(props.id),
  })
  if (query.isLoading) return <LoadingState />
  if (!query.data || query.isError)
    return <ErrorState onRetry={() => void query.refetch()} />
  const data = query.data
  const effective = data.effective_models ?? []
  const eligible = props.reset ? data.inherited_models : data.route_models
  const models = props.scope === 'none' ? [] : (eligible ?? [])
  return (
    <section className='bg-muted/30 space-y-2 rounded-lg border p-3 text-sm'>
      <p className='font-medium'>{data.parent_name}</p>
      <div className='flex flex-wrap gap-3'>
        <span>
          {t('Available models')} · {formatNumber(effective.length, locale)}
        </span>
        <span>
          {t('Below cost')} · {formatNumber(data.below_cost, locale)}
        </span>
      </div>
      <details>
        <summary className='cursor-pointer'>
          {t('Eligible before local restrictions')} ·{' '}
          {formatNumber(models.length, locale)}
        </summary>
        <p className='text-muted-foreground mt-2 max-h-36 overflow-y-auto break-words'>
          {models.join(', ') || '—'}
        </p>
      </details>
    </section>
  )
}
